# server-dashboard

Shows the state of my home server, an old laptop with Debian 13, on its own screen. systemd starts it at boot, so it is there without logging in. It is one program, written in Go without other libraries.

![Tab 1 with example values](docs/images/system.gif)

| `2` Sessions | `3` Processes | `0` Power |
|---|---|---|
| ![Tab 2 with example values](docs/images/sessions.png) | ![Tab 3 with example values](docs/images/processes.png) | ![Tab 0](docs/images/power.png) |

- **System**: CPU, memory, disk, battery, temperature and network
- **Sessions**: who is connected with SSH and what runs in tmux. `Enter` shows more, `k` ends one
- **Processes**: what is running, like `htop`, with a filter, sorting and signals
- **Power**: `poweroff` and `reboot`

Nobody has to log in to use the keys, so anyone at the laptop can. All keys, and how it works: [docs/dashboard.md](docs/dashboard.md)

## Install

On the server, with Debian 13 or another Linux that has systemd and Go 1.24.

### 1. Install Git, Go and tmux

```sh
sudo apt install git golang tmux
```

### 2. Download and build

```sh
git clone https://github.com/hyunseop827/server-dashboard.git ~/developer/server-dashboard
cd ~/developer/server-dashboard
go build -o bin/dashboard ./cmd/dashboard
```

Steps 3 and 4 use the files in `setup/`. They are written for the account `hyunseop`, so put in your own:

```sh
sed -i "s/hyunseop/$USER/g" setup/*
```

### 3. Start it at boot

```sh
sudo cp setup/dashboard.service /etc/systemd/system/
sudo systemctl enable --now dashboard
```

The dashboard is now on the screen, in place of the login prompt. To log in there, press `Ctrl+Alt+F2`. `Ctrl+Alt+F1` goes back.

### 4. Allow poweroff and reboot

```sh
sudo install -m 440 setup/sudoers /etc/sudoers.d/dashboard
```

Tab `0` needs this, because it cannot type a password for `sudo`. It allows every program of your account to run these two commands without one.

## Update

```sh
cd ~/developer/server-dashboard
git pull
go build -o bin/dashboard ./cmd/dashboard
sudo systemctl restart dashboard
```

If `setup/dashboard.service` has changed, do step 3 again before the restart.

## See it on another computer

It reads files that only Linux has, so it runs on the server. SSH brings the same screen and keys to another terminal, such as the one on a Mac. `Ctrl+C` closes it.

```sh
ssh -t hyunseop@192.168.0.10 developer/server-dashboard/bin/dashboard
```
