package main
import(
  "syscall"
  "log"
  "os/exec"
)
func child(rootfs string, args []string) {
    must(syscall.Sethostname([]byte("box")))

    // Stop mount events from propagating back to the host.
    must(syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""))

    must(pivotRoot(rootfs))
    must(syscall.Mount("proc", "/proc", "proc", 0, ""))
    must(setupDev())

    env := []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root"}
    path, err := exec.LookPath(args[0])
    if err != nil {
        log.Fatalf("%s: command not found", args[0])
    }

    // Replace this process with the user's command, which becomes PID 1.
    must(syscall.Exec(path, args, env))
}

func must(err error) {
    if err != nil {
        log.Fatal(err)
    }
}
