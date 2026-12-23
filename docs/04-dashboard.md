# Dashboard

Shows the state of the home server in two places.

- **Laptop screen**: appears instead of the login prompt when the laptop starts. The keyboard changes tabs, ends SSH connections and tmux sessions, filters processes and sends signals to them, and turns the server off or restarts it.
- **Browser on the Mac**: over SSH. It only shows things.

How to install, update and use it is in the [README](../README.md).

Status: version 3 (2026-12-22). It starts by itself on the real laptop.

## What the state means

| State | Meaning |
|---|---|
| Online (green) | All is well |
| Error (orange) | The reason is next to it: a service failed, the CPU is at 95°C or the SSD at 80°C or more, memory or a disk is more than 90% full, or the dashboard has a bug |
| Offline (red) | On the Mac: the home server does not answer. It may be off, or only SSH is disconnected. On the laptop: there is no network |

On the laptop, `(AC)` or `(battery)` next to the state tells where the power comes from. Running on battery is not an error.

The text is in English because the Linux console has no Korean letters. Korean in a command is shown as `?`.

## How it works

```
/proc, /sys, tmux ──▶ dashboard ──▶ laptop screen
                          └───────▶ browser on the Mac
```

It reads the state every 2 seconds, and right after something was ended. The laptop screen is drawn again every second, or 15 times a second while the logo turns, and the browser asks every 2 seconds. The last 10 minutes are kept in memory for the graphs. Nothing is saved to a file, so they are gone when it stops.

| Code | What it does |
|---|---|
| `internal/status/` | Reads the state, finds errors |
| `internal/screen/` | Draws on the laptop screen, reads its keyboard, ends sessions, sends signals and runs `poweroff` and `reboot` |
| `cmd/dashboard/main.go` | Starts everything, web server |
| `cmd/dashboard/web/` | The web page (HTML, CSS, JavaScript). It is built into the program |
| `systemd/dashboard.service` | Starts it at boot |
| `sudoers.d/dashboard` | Allows `poweroff` and `reboot` without a password |

## Where the numbers come from

Linux shows its state as files. The commands on the right show the same values that the dashboard reads.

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
- **There is one CPU bar for each thread.** The i5-10210U has 4 cores with 2 threads each, so there are 8, like in `htop`.
- **For a process, 100% CPU is one full thread.** With several threads it can go over 100%, like in `htop`.
- **Memory uses `MemAvailable`, not `MemFree`.** Linux keeps files in spare memory and empties it when needed.
- **An SSH connection that waits for a command runs nothing now.** Only the shell is open.
- **An SSH connection without a screen runs no program.** It only forwards a port (`ssh -N`), or someone is logging in.

## Decisions

| Decision | Reason |
|---|---|
| Start with systemd | It starts at boot, and again 3 seconds after a crash |
| tty1 on the laptop | It is the first screen after boot. tty0 is not one screen, it means "the screen that is shown now" |
| Copy the service file to `/etc` | systemd reads it as root. With a link, a normal account could get root through it |
| Build on the home server | To change the code there with Claude Code later |
| Go | The same program was also written in C to compare. C needs 2MB of memory and 201 lines, Go 13MB and 107 lines. With 16GB that does not matter, and Go comes with a web server |
| Web page only on `127.0.0.1` | It shows every running command, so only people who can log in with SSH should see it |
| Only answer to `localhost` | Stops other websites from reading it through the browser of the Mac |
| Run as a normal account | Everything it needs can be read without root. It also means that signals only reach the programs of `hyunseop`, because nobody has to log in to use the keyboard |
| `sudo` only for `poweroff` and `reboot` | These two need root. The rule in `sudoers.d/dashboard` allows them without a password, so the dashboard can stay a normal account. Someone at the laptop could also press its power button |
| Nothing is chosen at first, and the first button is `back` or `no` | One wrong key must not end anything |
| Ending things only from the laptop screen | The web page stays without any way to change the server |
| Closing SSH with TERM to its `sshd` process | bash ignores TERM. `sshd` closes the connection, and then the programs in it end too. This process runs as the account that logged in, so root is not needed |
| Signal, PID and start time | Linux gives the PID of an ended process to a new one. So before sending, it checks that the start time is the same |
| Its own code for the logo | `fetch` draws on the same terminal, so the two cannot run on one screen |
| One file for each logo | The logos are from `fastfetch`, in `internal/screen/logos/`. The penguin and Manjaro were drawn again in ASCII letters, NixOS got letters that the font of the console has, and each logo has a second color. At first the file with the ID from `/etc/os-release` is used, such as `debian.txt`. `internal/screen/logo.go` says how to add one |
| The same room for every logo | When another one is chosen, the rest of the screen does not move |
| Send only the letters that changed | The logo changes 15 times a second. The whole screen is sent once a second, to repair what kernel messages or a new font did to it |
| No libraries | What comes with Go is enough |

## What was tested

In a virtual machine that was really booted (Ubuntu 25.10, systemd 257, Go 1.24):

- It appears on the screen at boot. After it is killed, it is back in a few seconds.
- It changes to offline without a network, to error when a service fails, and to `(battery)` when the charger is unplugged.
- `Ctrl+Alt+F2` gives a login prompt.
- With the real keyboard: tabs, the filter, and signals. A program of `hyunseop` ended, and one of root was refused.
- One SSH connection was killed while the others stayed open. The same with tmux sessions. With `no`, all of them stayed.
- On tab 0, `poweroff` turned the machine off. `reboot` started it again, and the dashboard came back. With `no`, or without the rule for `sudo`, it kept running.
- A new version can be built while it runs, and `restart` switches to it.

With version 1, on a test Linux:

- Four SSH connections were shown correctly: a terminal, `tmux`, SFTP and port forwarding.
- Memory and disk matched `free` and `df`.
- `192.168.0.10:8080` did not open from another device.

Temperature, battery and Wi-Fi strength were only tested with fake devices and files. The names differ between laptops, so check them on the real one. How smoothly the logo turns there is also not known yet.

## Not there yet

Outside IP, and the state of the tunnel (direct or relayed, speed). The tunnel is a separate project, and only its program will know them.
