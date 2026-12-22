# Plan

Go to the next step only after the goal of the current one is reached.

Status: draft (2026-12-22)

| Step | What to build | Goal |
|---|---|---|
| 0 | Preparation | `ssh` to the home server without a password |
| 1 | Both programs on one Mac | `ssh` to the home server through our programs |
| 2 | Numbers, ACKs, sending again | `ssh` survives when 10% of the packets are lost |
| 3 | `home_agent` on the home server | `ssh` and `scp` work on the home Wi-Fi |
| 4 | Many pieces at a time | Sending 1GB is at least half as fast as plain `scp` |
| 5 | Encryption | Only the registered Mac can connect |
| 6 | Hole punching and the Worker | Connect from a Wi-Fi outside the home |
| 7 | Relay and automatic start | Connects even if the direct way is blocked, and runs after a reboot |

**Do not open a way in from outside the home before step 5 is done.**

## Step 0: Preparation

- [x] Install Go on the Mac: `brew install go`
- [x] Get an SSH key (uses the existing one)
- [x] Register the key on the home server: `ssh-copy-id hyunseop@192.168.0.10`
- [x] Check that it connects without a password: `ssh hyunseop@192.168.0.10`
- [ ] Turn off password login once the key works (see below)
- [x] Check the CPU of the home server: `x86_64`
- [ ] Set a fixed IP for the home server in the router: `192.168.0.10`
- [x] Keep the laptop on when the lid is closed (see below)
- [ ] Check the NAT at home: ask two STUN servers from the same UDP socket and compare the ports. If they differ, a direct connection is hard, so build the relay of step 7 earlier
- [ ] (Recommended) Install Tailscale on the home server for emergencies

Keep one connection open while turning off password login. If something goes wrong, undo it there.

```
echo 'PasswordAuthentication no' | sudo tee /etc/ssh/sshd_config.d/10-key-only.conf
sudo sshd -t && sudo systemctl reload ssh
```

The lid setting takes effect after a reboot.

```
sudo mkdir -p /etc/systemd/logind.conf.d
printf '[Login]\nHandleLidSwitch=ignore\n' | sudo tee /etc/systemd/logind.conf.d/lid.conf
```

## Step 1: Both programs on one Mac

Both programs run on the Mac. With `192.168.0.10:22` as the address that `home_agent` connects to, this can be tested without installing anything on the home server.

- [x] Make and read packets, with tests
- [x] Handle HELLO, OPEN, DATA, FIN, RESET, NO_SESSION
- [x] Handle several streams at the same time
- [x] `mac_proxy` only accepts connections from `127.0.0.1`
- [x] A real `ssh` from the Mac to the home server

Add this to `~/.ssh/config` on the Mac to avoid typing a long command every time. After that, `ssh home` connects.

```
Host home
  HostName 127.0.0.1
  Port 2222
  User hyunseop
  HostKeyAlias homeserver
```

To learn: TCP and UDP sockets, doing several things at once in Go

## Step 2: Numbers, ACKs, sending again

- [ ] An option that drops packets on purpose. First see how `ssh` breaks with it
- [x] Put received pieces in order
- [x] ACKs and sending again
- [x] Automatic tests with lost, mixed up and doubled packets
- [ ] Run with `-drop 10` on the Mac and `ssh` to the home server

To learn: how TCP protects data

## Step 3: Move to the home server

On the home server:

```
cd ~/developer/homeserver
git pull
go build -o bin/home_agent ./cmd/home_agent
```

- [ ] PING and PONG, end sessions that were quiet for a long time
- [ ] Run `home_agent` as a normal account, not as root
- [ ] Check `ssh`, `scp` and VS Code Remote-SSH

It is normal that this is slow. It sends one piece and waits for the answer.

To learn: running and managing programs on Linux

## Step 4: Speed

- [ ] Send 1GB with plain `scp` to have a speed to compare with
- [ ] Send many pieces at a time
- [ ] Slow down when pieces get lost
- [ ] Check that typing in `ssh` stays quick while a file is being sent
- [ ] Measure again with a simulated delay of 30ms and a loss of 1%

If this is too hard to build, replace only this layer with a KCP or QUIC library.

To learn: sliding window, congestion control

## Step 5: Encryption

Write the security document first.

- [ ] Make a key on each device and register them with each other at home
- [ ] Exchange a new key for every connection (with a Noise IK library)
- [ ] Block replay attacks
- [ ] Check that a key that is not registered is refused

To learn: key exchange, authenticated encryption

## Step 6: Hole punching and the Worker

Write the document about exchanging addresses first.

- [ ] Find the outside address with STUN
- [ ] Get hole punching to work with outside addresses typed in by hand
- [ ] Exchange the addresses automatically through the Worker
- [ ] Use the home address when both are at home
- [ ] Test on the Wi-Fi of a cafe and on a phone hotspot

To learn: NAT, STUN, hole punching

## Step 7: Relay and automatic start

- [ ] Relay through the Worker if there is no direct connection within 5 seconds
- [ ] While relaying, try the direct way again every 30 seconds
- [ ] Stay connected when the Wi-Fi changes
- [ ] Start with systemd, and start again after a crash
- [ ] Run Claude Code inside `tmux`, close the Mac and check on it later

To learn: systemd, WebSocket

## Dashboard (built at the same time as the tunnel)

A small program apart from the tunnel. It also works over the SSH that is there today, so it does not wait for the tunnel. How to start it is in the [README](../README.md), the details are in [Dashboard](04-dashboard.md).

It only shows things for now. Buttons that control the server can be decided later.

- [x] Server state: IP, SSH, CPU, memory, disk, temperature, battery
- [x] Work state: `tmux`, processes
- [x] Run it on the real home server
- [ ] Check that temperature, battery and Wi-Fi strength are right
- [x] Check that it appears on the screen when the laptop starts (`systemd`)
- [ ] State of the tunnel: direct or relayed, speed (after step 7)

Goal: it appears when the laptop starts, the browser of the Mac shows it too, and other devices on the same Wi-Fi cannot open it

To learn: how Linux shows its state (`/proc`, `/sys`), web servers, systemd
