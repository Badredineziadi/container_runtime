package main
import(
  "fmt"
  "os"
  "path/filepath"
  "strconv"
  "strings"
)
type Limits struct {
    MemoryBytes int64
    MaxPids     int
    CPUPercent  int
}

var defaultLimits = Limits{
    MemoryBytes: 64 << 20, // 64 MiB
    MaxPids:     20,
    CPUPercent:  50,
}

func createCgroup(id string, limits Limits) (*os.File, func(), error) {
    dir := filepath.Join(cgroupRoot, "box-"+id)
    if err := os.Mkdir(dir, 0o755); err != nil {
        return nil, nil, err
    }

    settings := map[string]string{
        "memory.max":      strconv.FormatInt(limits.MemoryBytes, 10),
        "memory.swap.max": "0",
        "pids.max":        strconv.Itoa(limits.MaxPids),
        // cpu.max is "<quota> <period>" in microseconds.
        "cpu.max": fmt.Sprintf("%d 100000", limits.CPUPercent*1000),
    }
    for file, value := range settings {
        if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0o644); err != nil {
            os.Remove(dir)
            return nil, nil, fmt.Errorf("set %s: %w", file, err)
        }
    }

    f, err := os.Open(dir)
    if err != nil {
        os.Remove(dir)
        return nil, nil, err
    }

    cleanup := func() {
        f.Close()
        os.Remove(dir) // only succeeds once every process in it has exited
    }
    return f, cleanup, nil
}
func oomKilled(memoryEvents []byte) bool {
    for _, line := range strings.Split(string(memoryEvents), "\n") {
        fields := strings.Fields(line)
        if len(fields) == 2 && fields[0] == "oom_kill" {
            return fields[1] != "0"
        }
    }
    return false
}
