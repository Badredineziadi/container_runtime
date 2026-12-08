package main

import (
	"fmt"
	"os/exec"
)

const (
	bridgeName = "crt"
	bridgeIP   = "10.10.0.1/24"
	subnet     = "10.10.0.0/24"
)

type Config struct {
	containerID  string
	containerPID int
	portMap      map[int]int
}

func ensureBridge() error {
	if err := exec.Command("ip", "link", "show", bridgeName).Run(); err == nil {
		return nil
	}

	cmds := [][]string{
		{"ip", "link", "add", bridgeName, "type", "bridge"},
		{"ip", "addr", "add", bridgeIP, "dev", bridgeName},
		{"ip", "link", "set", bridgeName, "up"},
		{"sysctl", "-w", "net.ipv4.ip_forward=1"},
		{"iptables", "-t", "nat", "-A", "POSTROUTING", "-s", subnet, "-j", "MASQUERADE"},
	}
	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("run %v: %s: %w", args, string(out), err)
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
