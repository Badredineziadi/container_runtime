package main
import(
  "fmt"
  "syscall"
  "unsafe"
)

//capability numbers(linux/capability.h)
const (
	capChown          = 0
	capDacOverride    = 1
	capFowner         = 3
	capFsetid         = 4
	capKill           = 5
	capSetgid         = 6
	capSetuid         = 7
	capSetpcap        = 8
	capNetBindService = 10
	capNetRaw         = 13
	capSysChroot      = 18
	capMknod          = 27
	capAuditWrite     = 29
	capSetfcap        = 31
)
//capabilities allow list
var capsToKeep = []uint{
	capChown, capDacOverride, capFowner, capFsetid, capKill, capSetgid,capSetuid, capSetpcap, capNetBindService, capNetRaw,capSysChroot, capMknod, capAuditWrite, capSetfcap,
}
//prctl/capset constants
const (
	prCapbsetDrop        = 24
	prSetNoNewPrivs      = 38
	prCapAmbient         = 47
	prCapAmbientClearAll = 4
	capabilityVersion3   = 0x20080522 // two 32-bit words: caps 0-31 and 32-63
)

//kernel's structs
type capHeader struct{
  version uint32
  pid int32
}
type capdData struct{
  effective uint32
  permitted uint32
  inheritable uint32
}

func prctl(option,args2 uintptr) error{
  _,_,errno:=syscall.RawSyscall6(syscall.SYS_PRCTL, option, args2, 0, 0, 0, 0)
  if errno !=0{
    return errno
  }
  return nil
}
//drop capabilities keeps only capsToKeep
func dropCapabilities()error{
  var keep uint64
  for _,c:=range capsToKeep{
    keep |=1 << c
  }
  //1-bounding set:drop everything not kept
  for c:= uintptr(0);c<64; c++{
    if keep&(1<<c)!=0{
      continue
    }
    if err := prctl(prCapbsetDrop, c); err == syscall.EINVAL {
			break
		} else if err != nil {
			return fmt.Errorf("drop capability %d: %w", c, err)
		}
		
  }
  // 2. Ambient set: clear (EINVAL = old kernel without ambient caps).
	if err := prctl(prCapAmbient, prCapAmbientClearAll); err != nil && err != syscall.EINVAL {
		return fmt.Errorf("clear ambient caps: %w", err)
	}

	// 3. Effective and permitted = kept caps, inheritable = empty.
	lo, hi := uint32(keep), uint32(keep>>32)
	header := capHeader{version: capabilityVersion3}
	data := [2]capdData{{lo, lo, 0}, {hi, hi, 0}}
	_, _, errno := syscall.RawSyscall(syscall.SYS_CAPSET,
		uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&data[0])), 0)
	if errno != 0 {
		return fmt.Errorf("capset: %w", errno)
	}
	return nil
}

// setNoNewPrivs: execve can no longer grant extra privileges. Irreversible.
func setNoNewPrivs() error {
	if err := prctl(prSetNoNewPrivs, 1); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	return nil
}

