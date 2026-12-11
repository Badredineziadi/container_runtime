#!/usr/bin/env bash
# Network test commands for the "box" runtime (bridge crt0, subnet 10.10.0.0/24).
# NOT meant to be run in one go: copy and run one section at a time.
# Each section says what to run and what you should see.
 
IMG=/var/lib/box/images/alpine        # the Alpine rootfs (set it in every new terminal)
 
# A helper that prints everything ensureBridge is responsible for.
show() {
  echo "--- link";  ip link show crt0 | head -1                      # flags must include UP
  echo "--- addr";  ip -4 addr show dev crt0 | grep inet             # 10.10.0.1/24
  echo "--- nat";   sudo iptables -t nat -S POSTROUTING | grep 10.10.0.0   # exactly one MASQUERADE rule
  echo "--- fwd";   cat /proc/sys/net/ipv4/ip_forward                # 1
}
 
 
# ============================================================ 1. BRIDGE
# Each test breaks one thing, then runs a container (box run calls ensureBridge).
# Expected after each: `show` is back to normal, and still ONE nat rule.
 
# 1.1 First run creates everything
sudo ./box run $IMG /bin/true ; show
 
# 1.2 Idempotency: running again must change nothing (same MAC, same single rule)
sudo ./box run $IMG /bin/true ; show
 
# 1.3 Bridge deleted -> recreated (the interface index and MAC change)
sudo ip link del crt0
sudo ./box run $IMG /bin/true ; show
 
# 1.4 Address removed -> re-added
sudo ip addr flush dev crt0
sudo ./box run $IMG /bin/true ; show
 
# 1.5 Interface down -> brought up (look at UP in the <flags>, not the "state" column)
sudo ip link set crt0 down
sudo ./box run $IMG /bin/true ; ip link show crt0 | head -1
 
# 1.6 NAT rule deleted -> re-added (-C finds it absent, then -A adds it)
sudo iptables -t nat -D POSTROUTING -s 10.10.0.0/24 -j MASQUERADE
sudo ./box run $IMG /bin/true
sudo iptables -t nat -S POSTROUTING | grep -c MASQUERADE            # must print 1
 
# 1.7 Forwarding off -> switched on
sudo sysctl -w net.ipv4.ip_forward=0
sudo ./box run $IMG /bin/true
cat /proc/sys/net/ipv4/ip_forward                                   # must print 1
 
# 1.8 Not root: must print an error that names the failing step and the reason
./box run $IMG /bin/true
 
# (the exit codes you measured by hand, in case you need them again)
sudo iptables -t nat -C POSTROUTING -s 10.10.0.0/24 -j MASQUERADE; echo $?   # 0 present, 1 absent, 4 not root
sudo ip link add crt0 type bridge; echo $?                                    # 2 + "File exists"
sudo ip addr add 10.10.0.1/24 dev crt0; echo $?                               # 2 + "Address already assigned"
 
 
# ================================================== 2. CONTAINER NETWORK
# Terminal 1: start a container that stays alive. The log prints "container IP: 10.10.0.x".
sudo ./box run $IMG /bin/sleep 3600
 
# Terminal 2: find the container's process (the sleep) and keep it in a variable.
ps -ef | grep '[s]leep 3600'          # 4 lines: sudo, sudo helper, box (= container id), sleep
PID=$(pgrep -nxf '/bin/sleep 3600')   # the sleep process seen from the host
echo "[$PID]"                         # must show ONE number between the brackets
 
ip -br link show master crt0               # host end vh<id> is attached to the bridge
sudo nsenter -t $PID -n ip -br addr        # inside the container: eth0 with 10.10.0.x/24, lo UP
sudo nsenter -t $PID -n ip route           # default via 10.10.0.1
ping -c1 10.10.0.2                         # host -> container (use the IP from the log line)
sudo nsenter -t $PID -n ping -c1 10.10.0.1 # container -> bridge
sudo nsenter -t $PID -n ping -c1 8.8.8.8   # container -> internet (needs NAT + FORWARD)
 
# Optional: watch the traffic on the bridge while you ping (run in another terminal)
sudo tcpdump -i crt0 -n -e
 
# A real TCP conversation: listener inside the container's namespace, client on the host
sudo nsenter -t $PID -n nc -l 9000         # terminal A
nc 10.10.0.2 9000                          # terminal B: what you type appears in A
sudo nsenter -t $PID -n ss -tlnp           # shows port 9000 listening inside the container
 
 
# ========================================= 3. TWO CONTAINERS (the bridge switching)
# Start a second container in a third terminal, then:
sudo ./box run $IMG /bin/sleep 3600                         # gets the next IP (10.10.0.3)
PID2=$(pgrep -nxf '/bin/sleep 3600')                        # newest sleep = the second one
sudo nsenter -t $PID  -n ping -c1 10.10.0.3                 # container 1 -> container 2
sudo nsenter -t $PID2 -n ping -c1 10.10.0.2                 # container 2 -> container 1
ip -br link show master crt0                                # two host veths on the bridge
 
 
# ================================================================ 4. TEARDOWN
# Kill container 1's sleep from the host (kill -9: PID 1 in a namespace ignores other signals)
ls /var/lib/box/containers                 # the container id directory (with an `ip` file inside)
sudo kill -9 $PID                          # terminal 1 returns to the prompt (exit code 137)
 
ip -br link show type veth                 # the host veth is gone
ls /var/lib/box/containers                 # the id directory is gone
findmnt | grep box                         # no leftover overlay mounts
ls /sys/fs/cgroup | grep -c box            # no leftover cgroup (adjust the pattern to your naming)
show                                       # bridge, address and NAT rule are STILL there (shared)
 
# IP reuse: a new container must take the freed address (10.10.0.2 again)
sudo ./box run $IMG /bin/sleep 3600
 
 
# ============================================================ 5. NORMAL EXIT
# The command ends by itself: the deferred teardown must leave nothing behind.
ip -o link show type veth | wc -l          # note the count
ls /var/lib/box/containers | wc -l         # note the count
sudo ./box run $IMG /bin/sleep 2           # returns after 2 seconds, exit code 0
ip -o link show type veth | wc -l          # same count as before
ls /var/lib/box/containers | wc -l         # same count as before
 
 
# ============================================================ 6. CLEAN UP BY HAND
# Only if something was left behind (Ctrl-C on box, kill -9 of the parent, a crash):
sudo pkill -9 sleep                                           # stop leftover containers (careful: kills ALL sleeps)
findmnt | grep box                                            # leftover overlays: umount -l each mount point
sudo rmdir /sys/fs/cgroup/"$LEFTOVER_CGROUP"                          # leftover cgroups
sudo rm -rf /var/lib/box/containers/"$LEFTOVER_ID"                # only after unmounting!
sudo ip link del crt0                                         # bridge (the next run recreates it)
sudo iptables -t nat -D POSTROUTING -s 10.10.0.0/24 -j MASQUERADE
 
