package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const (
	bridgeName = "crt0"
	bridgeIP   = "10.10.0.1/24"
	subnet     = "10.10.0.0/24"
)

// runCmd runs a command and returns an error that includes its output.
func runCmd(args ...string) error {
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s: %w", args, strings.TrimSpace(string(out)), err)
	}
	return nil
}

// runTolerating runs a command and treats "exit code 2 + message contains
// alreadyMsg" as success (the thing already exists). Anything else is an error.
func runTolerating(alreadyMsg string, args ...string) error {
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 2 &&
		strings.Contains(string(out), alreadyMsg) {
		return nil
	}
	return fmt.Errorf("%v: %s: %w", args, strings.TrimSpace(string(out)), err)
}

func ensureLink() error {
	return runTolerating("File exists", "ip", "link", "add", bridgeName, "type", "bridge")
}

func ensureAddr() error {
	return runTolerating("Address already assigned", "ip", "addr", "add", bridgeIP, "dev", bridgeName)
}

func ensureUp() error {
	return runCmd("ip", "link", "set", bridgeName, "up")
}

func ensureForwarding() error {
	const forwardingFile = "/proc/sys/net/ipv4/ip_forward"
	data, err := os.ReadFile(forwardingFile)
	if err != nil {
		return fmt.Errorf("read ip_forward: %w", err)
	}
	if strings.TrimSpace(string(data)) == "1" {
		return nil
	}
	if err := os.WriteFile(forwardingFile, []byte("1"), 0644); err != nil {
		return fmt.Errorf("enable ip_forward: %w", err)
	}
	return nil
}

func natRuleArgs(action string) []string {
	return []string{
		"iptables", "-t", "nat", action, "POSTROUTING",
		"-s", subnet, "-j", "MASQUERADE",
	}
}

func ensureNAT() error {
	args := natRuleArgs("-C")
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err == nil {
		return nil // rule already present
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return fmt.Errorf("check NAT rule: %w", err)
	}
	if exitErr.ExitCode() != 1 {
		return fmt.Errorf("check NAT rule: exit %d: %s", exitErr.ExitCode(), strings.TrimSpace(string(out)))
	}
	// exit 1 = rule absent
	return runCmd(natRuleArgs("-A")...)
}

func ensureBridge() error {
	steps := []struct {
		name string
		fn   func() error
	}{
		{"link", ensureLink},
		{"address", ensureAddr},
		{"up", ensureUp},
		{"ip_forward", ensureForwarding},
		{"nat", ensureNAT},
	}
	for _, s := range steps {
		if err := s.fn(); err != nil {
			return fmt.Errorf("ensure bridge %s: %w", s.name, err)
		}
	}
	return nil
}

func setupPortMapping(containerIP string, portMap map[int]int) error {
	for hostPort, containerPort := range portMap {
		args := []string{
			"-t", "nat", "-A", "PREROUTING",
			"-p", "tcp", "--dport", fmt.Sprintf("%d", hostPort),
			"-j", "DNAT", "--to-destination",
			fmt.Sprintf("%s:%d", containerIP, containerPort),
		}
		cmd := exec.Command("iptables", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("iptables port mapping %d->%d: %s: %w",
				hostPort, containerPort, string(out), err)
		}
	}

	return nil
}

func cleanupPortMapping(containerIP string, portMap map[int]int) {
	for hostPort, containerPort := range portMap {
		args := []string{
			"-t", "nat", "-D", "PREROUTING",
			"-p", "tcp", "--dport", fmt.Sprintf("%d", hostPort),
			"-j", "DNAT", "--to-destination",
			fmt.Sprintf("%s:%d", containerIP, containerPort),
		}
		_ = exec.Command("iptables", args...).Run()
	}
}
