# Architecture

A program that connects the Mac to the home server with SSH from anywhere. File transfer, remote coding and running agents all happen on top of that connection.

Status: draft (2026-12-22)

## How data flows

```
ssh ──TCP── mac_proxy ══UDP══ home_agent ──TCP── sshd
   (on the Mac)         (internet)       (on the server)
```

1. `ssh` connects to `127.0.0.1:2222` on the Mac, where `mac_proxy` is waiting.
2. `mac_proxy` cuts the data into small pieces, numbers them, encrypts them and sends them over UDP.
3. `home_agent` decrypts the pieces and puts them in order. `mac_proxy` sends missing pieces again.
4. `home_agent` connects to `127.0.0.1:22` on the server with TCP and passes the data to `sshd`.
5. The answer takes the same way back.

## Three programs

| Program | Runs on | What it does |
|---|---|---|
| `mac_proxy` | Mac | Takes local TCP and sends it over UDP |
| `home_agent` | Home server (always on) | Takes UDP and passes it to `sshd` |
| Worker | Cloudflare | Tells each side the address of the other. Relays the data if there is no direct way |

## Layers inside the programs

Both programs have the same layers. A layer only knows the one right below it.

| Layer | Job | Built in step |
|---|---|---|
| Streams | Give each TCP connection a number, open it and close it | 1 |
| Order and resending | Numbers, ACKs, sending again, speed | 2, 4 |
| Encryption | Check who is on the other side, encrypt | 5 |
| Path | Direct UDP, or a relay through the Worker | 6, 7 |

Order and resending are above the path. So SSH stays connected when the Wi-Fi changes, or when a direct path turns into a relay.

## The home server (checked on 2026-12-22)

| Item | Value |
|---|---|
| Model, OS | TFX245S laptop, Debian 13 (no desktop) |
| CPU | Intel i5-10210U, x86_64, has AES |
| Memory | 16GB |
| Storage | 477GB SSD (427GB free) |
| Network | Wi-Fi for now (`wlo1`). There is also a LAN port (`enp3s0`) |

With a cable the IP may change. Then set `192.168.0.10` for the LAN port in the router.

## Folders

```
cmd/mac_proxy/      program for the Mac
cmd/home_agent/     program for the home server
internal/packet/    makes and reads packets (used by both programs)
internal/tunnel/    streams, order, resending (used by both programs)
worker/             Cloudflare Worker (from step 6)
cmd/dashboard/      home server dashboard
internal/status/    reads the state of the server (used by the dashboard)
internal/screen/    draws on the laptop screen (used by the dashboard)
systemd/            settings that start programs at boot
docs/               design documents
```

The code is written on the Mac and pushed to GitHub. Programs for the home server are built there, in `~/developer/server-dashboard`.

## Decisions

| Decision | Reason |
|---|---|
| A local proxy, not TUN | It needs no virtual network card and no root, and it is a way to learn about resending |
| Go | One file to run, and the Mac can build programs for Linux |
| Direct by default, relay as a backup | The goal is to use the relay as little as possible |
| Where to connect is only set in `home_agent` | If a packet could choose the address, the whole home network would be open |
| Home network only until there is encryption | Before that, nobody can tell who sent a packet |

## Dashboard

It shows the state of the home server on the laptop screen and in the browser of the Mac. The web page is only open on `127.0.0.1` of the server, and the Mac reaches it over SSH. So it is not on the internet, and the tunnel does not have to know about it. See [Dashboard](04-dashboard.md).

## Not planned

- File transfer: use `scp`, `rsync` or an SFTP app.
- Managing agents: use `tmux`.
- An iPhone app or a special browser
- Sharing with other people

## Documents

- [Packet rules](02-protocol.md)
- [Plan](03-plan.md)
- [Dashboard](04-dashboard.md)
- Exchanging addresses: to be written before step 6
- Security: to be written before step 5
