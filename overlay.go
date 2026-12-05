package main
import(
  "fmt"
  "os"
  "path/filepath"
  "syscall"
)
func mountOverlay(id, image string) (string, func(), error) {
    dir := filepath.Join(stateDir, id)
    upper := filepath.Join(dir, "upper")
    work := filepath.Join(dir, "work")
    merged := filepath.Join(dir, "merged")

    for _, d := range []string{upper, work, merged} {
        if err := os.MkdirAll(d, 0o700); err != nil {
            return "", nil, err
        }
    }

    opts := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", image, upper, work)
    if err := syscall.Mount("overlay", merged, "overlay", 0, opts); err != nil {
        os.RemoveAll(dir)
        return "", nil, fmt.Errorf("mount overlay: %w", err)
    }

    cleanup := func() {
        syscall.Unmount(merged, syscall.MNT_DETACH)
        os.RemoveAll(dir)
    }
    return merged, cleanup, nil
}
