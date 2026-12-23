# server-dashboard

Shows the state of my home server, an old laptop with Debian 13: CPU, memory, disk, temperature, battery, network, SSH, tmux and processes.

- **On the laptop screen**: appears at boot, without logging in. The keyboard can also end SSH connections, tmux sessions and processes, and turn the server off.
- **In a browser on the Mac**: over SSH.

How it works, and why it is made this way: [docs/dashboard.md](docs/dashboard.md)

## Install

On the server:

```sh
sudo apt install git golang tmux
git clone git@github.com:hyunseop827/server-dashboard.git ~/developer/server-dashboard
cd ~/developer/server-dashboard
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
ExecStart=/home/hyunseop/developer/server-dashboard/bin/dashboard -screen
```

## Allow poweroff and reboot

Tab `0` runs `sudo poweroff` and `sudo reboot`, but it cannot type a password. `sudoers.d/dashboard` is a rule that allows these two without one. Copy it to where sudo looks:

```sh
sudo install -m 440 sudoers.d/dashboard /etc/sudoers.d/
```

This goes for every program of `hyunseop`. With another account, change the name in the file first. To undo it: `sudo rm /etc/sudoers.d/dashboard`

## Update

```sh
cd ~/developer/server-dashboard
git pull
go build -o bin/dashboard ./cmd/dashboard
sudo systemctl restart dashboard
```

If `systemd/dashboard.service` has changed, do this before the restart:

```sh
sudo cp systemd/dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload
```

## View on the laptop

| Key | What it does |
|---|---|
| `1` `2` `3` | System, Sessions (SSH and tmux), Processes |
| `0` | Power: `↓` chooses `poweroff`, and then `→` chooses `reboot`. `Enter` asks again first |
| `↑` `↓` | choose a logo, a session or a process |
| `←` `→` | go to the other side of tab 2 or 0, or to the other button of a window |
| `Enter` | show more about the session or process, or press the button |
| `k` | kill the session, or send a signal to the process. It asks again first |
| `/` | filter processes by command, account or PID. `Enter` when done, `Esc` to clear |
| `s` | sort processes by CPU, memory or PID |
| `Ctrl+Alt+F2` | login prompt. `Ctrl+Alt+F1` goes back to the dashboard |

Nobody has to log in first, so anyone at the laptop can turn it off, and end the sessions and programs of `hyunseop`, but not those of other accounts such as root.

## View on the Mac

In the browser: keep this running and open <http://localhost:8080>.

```sh
ssh -L 8080:127.0.0.1:8080 hyunseop@192.168.0.10
```

In the terminal: the same screen and keys as on the laptop. `Ctrl+C` closes it.

```sh
ssh -t hyunseop@192.168.0.10 developer/server-dashboard/bin/dashboard -screen -port 0
```

## Commands

| To | Run |
|---|---|
| see if it is running | `systemctl status dashboard` |
| read its messages | `sudo journalctl -u dashboard` |
| turn it off and get the login prompt back | `sudo systemctl disable --now dashboard`, then `sudo systemctl start getty@tty1` |
