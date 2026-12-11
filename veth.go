package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// gatewayAndPrefix derives the gateway IP and the prefix length from bridgeIP.
func gatewayAndPrefix() (string, int, error) {
	ip, ipnet, err := net.ParseCIDR(bridgeIP) // ip=10.10.0.1, ipnet=10.10.0.0/24
	if err != nil {
		return "", 0, fmt.Errorf("parse bridgeIP: %w", err)
	}
	ones, _ := ipnet.Mask.Size() // for /24: ones=24
	return ip.String(), ones, nil
}

// allocateIP picks the lowest free host address in the bridge subnet,
// records it in stateDir/<id>/ip and returns it (IPAM).
// NOTE: not safe for concurrent starts; add a flock if containers can start in parallel.
func allocateIP(id string) (string, error) {
	_, ipnet, err := net.ParseCIDR(bridgeIP)
	if err != nil {
		return "", fmt.Errorf("parse bridgeIP: %w", err)
	}
	gw, _, err := gatewayAndPrefix()
	if err != nil {
		return "", err
	}

	// collect already allocated addresses
	used := map[string]bool{gw: true}
	entries, err := os.ReadDir(stateDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read stateDir: %w", err)
	}
	for _, e := range entries {
		if e.Name() == id {
			continue
		}
		data, err := os.ReadFile(filepath.Join(stateDir, e.Name(), "ip"))
		if err == nil {
			used[strings.TrimSpace(string(data))] = true
		}
	}

	// generate candidate addresses
	base := ipnet.IP.To4()
	for host := 2; host < 255; host++ {
		candidate := net.IPv4(base[0], base[1], base[2], byte(host)).String()
		if used[candidate] {
			continue
		}
		dir := filepath.Join(stateDir, id)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", fmt.Errorf("create state dir: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "ip"), []byte(candidate), 0644); err != nil {
			return "", fmt.Errorf("record ip: %w", err)
		}
		return candidate, nil
	}
	return "", errors.New("no free IP addresses in " + subnet)
}

func hostVethName(id string) string      { return "vh" + id }
func containerVethName(id string) string { return "vc" + id }

func setupNetwork(id string, pid int) (ip string, err error) {
	gw, prefix, err := gatewayAndPrefix()
	if err != nil {
		return "", err
	}
	ip, err = allocateIP(id)
	if err != nil {
		return "", err
	}
	hostVeth := hostVethName(id)
	peer := containerVethName(id)
	pidStr := strconv.Itoa(pid)

	// rollback on failure
	defer func() {
		if err != nil {
			_ = exec.Command("ip", "link", "del", hostVeth).Run()
			_ = os.Remove(filepath.Join(stateDir, id, "ip"))
		}
	}()

	inNS := func(args ...string) []string {
		return append([]string{"nsenter", "-t", pidStr, "-n"}, args...)
	}
	steps := [][]string{
		{"ip", "link", "add", hostVeth, "type", "veth", "peer", "name", peer},
		{"ip", "link", "set", hostVeth, "master", bridgeName},
		{"ip", "link", "set", hostVeth, "up"},
		{"ip", "link", "set", peer, "netns", pidStr},
		inNS("ip", "link", "set", peer, "name", "eth0"),
		inNS("ip", "addr", "add", fmt.Sprintf("%s/%d", ip, prefix), "dev", "eth0"),
		inNS("ip", "link", "set", "eth0", "up"),
		inNS("ip", "link", "set", "lo", "up"),
		inNS("ip", "route", "add", "default", "via", gw),
	}
	for _, args := range steps {
		if err = runCmd(args...); err != nil {
			return "", fmt.Errorf("network setup: %w", err)
		}
	}
	return ip, nil
}

// teardownNetwork deletes the container's host veth (the peer goes with it).
// The NAT rule and the bridge are shared, so they are NOT touched here.
func teardownNetwork(id string) error {
	_ = os.Remove(filepath.Join(stateDir, id, "ip"))
	out, err := exec.Command("ip", "link", "del", hostVethName(id)).CombinedOutput()
	if err != nil && !strings.Contains(string(out), "Cannot find device") {
		return fmt.Errorf("delete veth: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}
