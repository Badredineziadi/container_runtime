package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// Classic BPF opcodes (linux/bpf_common.h).
const (
	bpfLd   = 0x00 // load into accumulator A
	bpfW    = 0x00 // 32-bit word
	bpfAbs  = 0x20 // absolute offset into seccomp_data
	bpfJmp  = 0x05 // jump
	bpfJeq  = 0x10 // jump if A == k
	bpfJset = 0x40 // jump if A & k != 0
	bpfK    = 0x00 // operand is the constant k
	bpfRet  = 0x06 // return a value
)

// What the filter returns (linux/seccomp.h): action | data.
const (
	seccompRetKillProcess = 0x80000000
	seccompRetErrno       = 0x00050000 // | errno
	seccompRetAllow       = 0x7fff0000
)

// Offsets inside struct seccomp_data { int nr; u32 arch; u64 ip; u64 args[6]; }
const (
	offsetNr   = 0
	offsetArch = 4
)

const (
	seccompSetModeFilter   = 1
	seccompFilterFlagTsync = 1
	x32SyscallBit          = 0x40000000
	auditArchX8664         = 0xC000003E
)

// x86_64 syscall numbers that Go's frozen "syscall" package does not define
// (arch/x86/entry/syscalls/syscall_64.tbl). Not valid on other architectures.
const (
	sysOpenByHandleAt  = 304
	sysSetns           = 308
	sysProcessVMReadv  = 310
	sysProcessVMWritev = 311
	sysKcmp            = 312
	sysFinitModule     = 313
	sysSeccomp         = 317
	sysBpf             = 321
	sysUserfaultfd     = 323
)

// One classic-BPF instruction (struct sock_filter, 8 bytes).
type bpfInstruction struct {
	code uint16
	jt   uint8
	jf   uint8
	k    uint32
}

// struct sock_fprog: the program handed to the kernel.
type bpfProgram struct {
	length uint16
	filter *bpfInstruction
}

// deniedSyscalls: everything is allowed EXCEPT these (they return EPERM).
var deniedSyscalls = []uint32{
	syscall.SYS_ADD_KEY, syscall.SYS_KEYCTL, syscall.SYS_REQUEST_KEY, // kernel keyring
	sysBpf, syscall.SYS_PERF_EVENT_OPEN, sysUserfaultfd,
	syscall.SYS_KEXEC_LOAD, syscall.SYS_INIT_MODULE, sysFinitModule, // kernel code
	syscall.SYS_DELETE_MODULE, syscall.SYS_REBOOT,
	syscall.SYS_SWAPON, syscall.SYS_SWAPOFF, syscall.SYS_ACCT,
	syscall.SYS_SETTIMEOFDAY, syscall.SYS_CLOCK_SETTIME, syscall.SYS_ADJTIMEX, // host clock
	syscall.SYS_MOUNT, syscall.SYS_UMOUNT2, syscall.SYS_PIVOT_ROOT, // filesystem layout
	syscall.SYS_UNSHARE, sysSetns, // new namespaces
	sysOpenByHandleAt,                     // classic escape
	sysProcessVMReadv, sysProcessVMWritev, // other processes' memory
	sysKcmp, syscall.SYS_LOOKUP_DCOOKIE, syscall.SYS_NFSSERVCTL,
	syscall.SYS_IOPL, syscall.SYS_IOPERM, syscall.SYS_SYSLOG, syscall.SYS_QUOTACTL,
}

func hostArch() (uint32, error) {
	if runtime.GOARCH != "amd64" {
		return 0, fmt.Errorf("seccomp: only amd64 is supported (syscall numbers differ on %s)", runtime.GOARCH)
	}
	return auditArchX8664, nil
}

// buildFilter assembles the BPF program:
//
//	0  A = arch
//	1  if A != hostArch -> KILL            (a 32-bit process must not dodge the list)
//	2  A = syscall number
//	3  if A & 0x40000000 -> KILL           (amd64 x32 ABI uses other numbers)
//	4.. for each denied syscall: if A == nr -> ERRNO(EPERM)
//	    RET ALLOW
//	    RET ERRNO(EPERM)
//	    RET KILL
func buildFilter() ([]bpfInstruction, error) {
	arch, err := hostArch()
	if err != nil {
		return nil, err
	}
	if len(deniedSyscalls) > 200 {
		return nil, fmt.Errorf("seccomp: too many rules for 8-bit jump offsets")
	}

	head := 4
	allow := head + len(deniedSyscalls) // index of RET ALLOW
	errno := allow + 1
	kill := allow + 2

	prog := []bpfInstruction{
		{bpfLd | bpfW | bpfAbs, 0, 0, offsetArch},
		{bpfJmp | bpfJeq | bpfK, 0, uint8(kill - 1 - 1), arch}, // jf: wrong arch -> kill
		{bpfLd | bpfW | bpfAbs, 0, 0, offsetNr},
		{bpfJmp | bpfJset | bpfK, uint8(kill - 3 - 1), 0, x32SyscallBit}, // jt: x32 -> kill
	}
	for i, nr := range deniedSyscalls {
		at := head + i
		prog = append(prog, bpfInstruction{bpfJmp | bpfJeq | bpfK, uint8(errno - at - 1), 0, nr})
	}
	prog = append(prog,
		bpfInstruction{bpfRet | bpfK, 0, 0, seccompRetAllow},
		bpfInstruction{bpfRet | bpfK, 0, 0, seccompRetErrno | uint32(syscall.EPERM)},
		bpfInstruction{bpfRet | bpfK, 0, 0, seccompRetKillProcess},
	)
	return prog, nil
}

// applySeccomp loads the filter into the kernel for ALL threads of this
// process. Call setNoNewPrivs first, and call this last before exec.
func applySeccomp() error {
	instructions, err := buildFilter()
	if err != nil {
		return err
	}
	prog := bpfProgram{length: uint16(len(instructions)), filter: &instructions[0]}
	_, _, errno := syscall.Syscall(sysSeccomp, seccompSetModeFilter,
		seccompFilterFlagTsync, uintptr(unsafe.Pointer(&prog)))
	if errno != 0 {
		return fmt.Errorf("seccomp: %w", errno)
	}
	return nil
}