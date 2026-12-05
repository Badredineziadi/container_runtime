package main
import(
  "fmt"
  "os"
  "path/filepath"
  "syscall"
)
func pivotRoot(newRoot string) error {
    // pivot_root requires the new root to be a mount point.
    if err := syscall.Mount(newRoot, newRoot, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
        return fmt.Errorf("bind mount: %w", err)
    }

    oldRoot := filepath.Join(newRoot, ".oldroot")
    if err := os.MkdirAll(oldRoot, 0o700); err != nil {
        return err
    }
    if err := syscall.PivotRoot(newRoot, oldRoot); err != nil {
        return fmt.Errorf("pivot_root: %w", err)
    }
    if err := os.Chdir("/"); err != nil {
        return err
    }

    // Detach the host's filesystem so nothing inside can reach it.
    if err := syscall.Unmount("/.oldroot", syscall.MNT_DETACH); err != nil {
        return fmt.Errorf("unmount old root: %w", err)
    }
    return os.Remove("/.oldroot")
}

func setupDev() error {
    if err := syscall.Mount("tmpfs", "/dev", "tmpfs", syscall.MS_NOSUID, "mode=755"); err != nil {
        return fmt.Errorf("mount /dev: %w", err)
    }

    devices := []struct {
        name         string
        major, minor int
    }{
        {"null", 1, 3},
        {"zero", 1, 5},
        {"random", 1, 8},
        {"urandom", 1, 9},
        {"tty", 5, 0},
    }
    for _, d := range devices {
        path := filepath.Join("/dev", d.name)
        if err := syscall.Mknod(path, syscall.S_IFCHR|0o666, d.major<<8|d.minor); err != nil {
            return fmt.Errorf("mknod %s: %w", path, err)
        }
        if err := os.Chmod(path, 0o666); err != nil { // undo the umask
            return err
        }
    }
    return nil
}
