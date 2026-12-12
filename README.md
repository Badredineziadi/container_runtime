# box

A minimal Linux container runtime written in Go, built from scratch to understand
how containers actually work. It uses only kernel primitives: namespaces, cgroups v2,
overlayfs, veth/bridge networking, capabilities and seccomp. No Docker, no runc.


## Usage

```bash
go build -o box .
sudo ./box run <rootfs-dir> <command> [args...]

# example (Alpine mini rootfs extracted at /var/lib/box/images/alpine)
sudo ./box run /var/lib/box/images/alpine /bin/sh
```

## Architecture

`box run` starts as the **parent**, prepares resources, then re-executes itself
(`/proc/self/exe child ...`) inside new namespaces. 
The **child** finishes the setup from the inside and replaces itself with the user's command, which becomes PID 1.


### Source layout

| File | Responsibility |
|---|---|
| `main.go` | entry point, dispatches `run` and `child` |
| `run.go` | parent: orchestration, exit codes, deferred cleanup |
| `child.go` | child: in-namespace setup, security, exec |
| `rootfs.go`, `overlay.go` | `pivot_root`, `/dev`, overlayfs lower/upper/work/merged |
| `cgroup.go` | cgroup v2 limits (`memory.max`, `pids.max`, `cpu.max`) |
| `bridge.go` | host bridge `crt0` (10.10.0.0/24), forwarding and NAT, idempotent `ensureBridge` |
| `veth.go` | per-container veth pair, IP allocation, teardown |
| `capabilities.go` | capability allowlist (bounding, effective, permitted, inheritable, ambient) |
| `seccomp.go` | seccomp-BPF denylist of dangerous syscalls |
| `config.go` | paths and constants (`stateDir`, `cgroupRoot`) |

### Networking

```
 container eth0 ──veth── vh<id> ──┐
 container eth0 ──veth── vh<id> ──┼── bridge crt0 (10.10.0.1/24) ── NAT (MASQUERADE) ── host uplink
 container eth0 ──veth── vh<id> ──┘
```

Each container gets a veth pair: one end attached to the bridge, the other moved into the
container's network namespace and renamed `eth0`, with an address from the subnet and a
default route via the bridge. Containers can reach each other, the host, and the internet.
The bridge and NAT rule are shared and repaired on every start; per-container resources
are removed on exit.

### Security layers

1. **Namespaces**: UTS, PID, mount, IPC, network
2. **cgroups v2**: memory, process count and CPU limits
3. **Capabilities**: a Docker-like allowlist; everything else is dropped from all five sets
4. **`no_new_privs`**: exec can never gain privileges
5. **seccomp**: dangerous syscalls (`mount`, `bpf`, `keyctl`, module loading, ...) return `EPERM`

## Status and limitations

- [x] Filesystem, cgroups, namespaces, networking, capabilities, seccomp
- [ ] Start-up synchronization between network setup and the command
- [ ] DNS (`/etc/resolv.conf` in the container)
- [ ] Port publishing (`-p host:container`)
- [ ] Signal handling and a `box cleanup` command
- [ ] User namespaces (the container still runs as real root, with reduced capabilities)
- [ ] `--cap-add` / `--cap-drop` flags, JSON seccomp profiles

## Tests

`network-tests.sh` lists the manual test commands for the bridge, container networking
and teardown.
