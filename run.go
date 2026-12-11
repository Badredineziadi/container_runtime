package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

func run(image string, args []string) int {
	id := strconv.Itoa(os.Getpid())
	if err := ensureBridge(); err != nil {
		log.Printf("network:%v", err)
		return 1
	}
	rootfs, cleanupFS, err := mountOverlay(id, image)
	if err != nil {
		log.Printf("filesystem: %v", err)
		return 1
	}
	defer cleanupFS()

	cgroup, cleanupCgroup, err := createCgroup(id, defaultLimits)
	if err != nil {
		log.Printf("cgroup: %v", err)
		return 1
	}
	defer cleanupCgroup()

	// Re-run this same binary as "child" inside the new namespaces.
	cmd := exec.Command("/proc/self/exe", append([]string{"child", rootfs}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS | // hostname
			syscall.CLONE_NEWPID | // process IDs
			syscall.CLONE_NEWNS | // mounts
			syscall.CLONE_NEWIPC | // shared memory, semaphores
			syscall.CLONE_NEWNET, // network interfaces
		UseCgroupFD: true, // start the child directly inside the cgroup
		CgroupFD:    int(cgroup.Fd()),
	}

	if err = cmd.Start(); err != nil {
		log.Printf("start:%v", err)
		return 1
	}
	ip, err := setupNetwork(id, cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		log.Printf("network: %v", err)
		return 1
	}
	defer func() {
		if err := teardownNetwork(id); err != nil {
			log.Printf("network teardown: %v", err)
		}
	}()
	log.Printf("container IP: %s", ip)

	err = cmd.Wait()

	if events, _ := os.ReadFile(filepath.Join(cgroup.Name(), "memory.events")); oomKilled(events) {
		log.Printf("container was killed: out of memory")
	}

	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exitErr):
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exitErr.ExitCode()
	default:
		log.Printf("run: %v", err)
		return 1
	}
}
