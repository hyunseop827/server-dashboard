# Dashboard

How to install and update it is in the [README](../README.md).

## State

| At the top left | Meaning |
|---|---|
| Online (green) | All is well |
| Error (orange) | The reason is next to it: a service failed, the CPU is at 95°C or the SSD at 80°C or more, memory or a disk is more than 90% full, or the dashboard has a bug |
| Offline (red) | There is no network. In the browser: the server does not answer |

`(AC)` or `(battery)` tells where the power comes from.

## Keys

| Key | What it does |
|---|---|
| `1` `2` `3` `0` | System, Sessions, Processes, Power |
| `↑` `↓` | choose a logo, a session, a process or `poweroff` |
| `←` `→` | go to the next tab. When something is chosen: to the other side of the tab, or to the other button of a window |
| `Enter` | show more about what is chosen, or press the button |
| `Esc` | close the window, choose nothing, or clear the filter |
| `k` | kill the session, or send a signal to the process. It asks again first |
| `/` | filter processes by command, account or PID |
| `s` | sort processes by CPU, memory or PID |

## Commands

| To | Run |
|---|---|
| see it in the browser of another computer | `ssh -L 8080:127.0.0.1:8080 hyunseop@192.168.0.10`, and open <http://localhost:8080> |
| see it in the terminal of another computer | `ssh -t hyunseop@192.168.0.10 developer/server-dashboard/bin/dashboard -screen -port 0` |
| see if it is running | `systemctl status dashboard` |
| read its messages | `sudo journalctl -u dashboard` |
| turn it off and get the login prompt back | `sudo systemctl disable --now dashboard`, then `sudo systemctl start getty@tty1` |
| ask for the password again before poweroff and reboot | `sudo rm /etc/sudoers.d/dashboard` |

## How it works

```
/proc, /sys, tmux ──▶ dashboard ──▶ screen of the server
                          └───────▶ browser, over SSH
```

It reads the state every 2 seconds. Nothing is saved to a file.

| Code | What it does |
|---|---|
| `internal/status/` | Reads the state, finds errors |
| `internal/screen/` | Draws the screen, reads the keyboard, ends sessions, sends signals and turns the server off |
| `cmd/dashboard/` | Starts both, and has the page for the browser |
| `setup/` | The service for systemd and the rule for `sudo` |

## Where the numbers come from

Linux shows its state as files. The commands on the right show the same values.

| Shown | Read from | See it yourself |
|---|---|---|
| CPU usage | `/proc/stat` | `grep cpu /proc/stat` |
| Load | `/proc/loadavg` | `cat /proc/loadavg` |
| Memory | `/proc/meminfo` | `head -3 /proc/meminfo` |
| Disk | asks the kernel (`statfs`) | `df -h /` |
| Temperature | `/sys/class/hwmon` | `grep . /sys/class/hwmon/*/name /sys/class/hwmon/*/temp1_input` |
| Battery | `/sys/class/power_supply` | `grep . /sys/class/power_supply/BAT*/capacity` |
| IP, router | asks the kernel, `/proc/net/route` | `ip a`, `ip route` |
| SSH | `/proc/net/tcp`, `/proc/PID/environ`, `/proc/PID/cwd` | `ss -tn sport = :22` |
| Processes | `/proc/PID/stat`, `/proc/PID/cmdline`, `/proc/PID/cwd` | `ps aux` |
| tmux | the `tmux` command | `tmux list-panes -a` |
| Failed services | the `systemctl` command | `systemctl --failed` |

- **CPU usage is not written anywhere.** Linux only counts the time spent working since boot. The dashboard reads it twice, 2 seconds apart, and uses the difference. Network speed works the same way.
- **For a process, 100% CPU is one full thread.** With several threads it can go over 100%, like in `htop`.
- **Memory uses `MemAvailable`, not `MemFree`.** Linux keeps files in spare memory and empties it when needed.

## Decisions

| Decision | Reason |
|---|---|
| tty1 | It is the first screen after boot. tty0 is not one screen, it means "the screen that is shown now" |
| Copy the service file to `/etc` | systemd reads it as root. With a link, a normal account could get root through it |
| Run as a normal account | It can read everything without root, and signals only reach the programs of that account |
| `sudo` only for `poweroff` and `reboot` | These two need root. Someone at the laptop could also press its power button |
| Nothing is chosen at first, and the first button is `back` or `no` | One wrong key must not end anything |
| The page for the browser only shows things, and only on `127.0.0.1` | It shows every running command, so only people who can log in with SSH should see it |
| Closing SSH with TERM to its `sshd` process | bash ignores TERM. `sshd` closes the connection, and the programs in it end too |
| Checking the start time before a signal | Linux gives the PID of an ended process to a new one |
| Logos from `fastfetch`, one file for each | `internal/screen/logo.go` says how to add one |
