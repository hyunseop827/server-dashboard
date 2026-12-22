# server-dashboard

Shows the state of my home server, an old laptop with Debian 13: CPU, memory, disk, temperature, battery, network, SSH, tmux and processes.

- **On the laptop screen**: appears at boot, without logging in.
- **In a browser on the Mac**: over SSH.

## Install

On the server:

```sh
sudo apt install git golang tmux
git clone git@github.com:hyunseop827/server-dashboard.git ~/developer/homeserver
cd ~/developer/homeserver
go build -o bin/dashboard ./cmd/dashboard
```

## Start at boot (systemd)

`systemd/dashboard.service` tells systemd which program to start. Copy it to where systemd looks, and turn it on:

```sh
sudo cp systemd/dashboard.service /etc/systemd/system/
sudo systemctl enable --now dashboard
```

`enable` starts it at every boot, and `--now` also starts it right away.

With another account or folder, change these two lines in the file first:

```ini
User=hyunseop
ExecStart=/home/hyunseop/developer/homeserver/bin/dashboard -screen
```

## Update

```sh
cd ~/developer/homeserver
git pull
go build -o bin/dashboard ./cmd/dashboard
sudo systemctl restart dashboard
```

If `systemd/dashboard.service` has changed, do this before the restart:

```sh
sudo cp systemd/dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload
```

## View

- **Laptop**: `Ctrl+Alt+F2` for a login prompt, `Ctrl+Alt+F1` for the dashboard.
- **Mac**: keep this running and open <http://localhost:8080>.

```sh
ssh -L 8080:127.0.0.1:8080 hyunseop@192.168.0.10
```

## Commands

| To | Run |
|---|---|
| see if it is running | `systemctl status dashboard` |
| read its messages | `sudo journalctl -u dashboard` |
| turn it off and get the login prompt back | `sudo systemctl disable --now dashboard`, then `sudo systemctl start getty@tty1` |

## Also in this repository

`cmd/home_agent` and `cmd/mac_proxy` are an SSH tunnel that is still being built. It will reach the server from outside the home. See [docs](docs/01-architecture.md).
