package cli

var usage = map[string]string{
	"main": `Usage: omcli <command> [arguments]

Commands:
  lockscreen [command]   Lock the screen and confirm the lock took effect
  ncdu [command]         Create or read ncdu snapshots
  sidecar [command]      Connect or disconnect an iPad with Sidecar
  iphone [command]       Connect to an iPhone SSH server over USB
  codex [command]        Recover from Codex thread-writer lock conflicts
  sentry [status|test]   Inspect reporting locally or send one synthetic event
  update [--check]       Check for or install the latest stable release
  update --beta          Install the latest published beta candidate
  update --reset         Remove the user-level update override
  help                   Show this help

Options:
  -h, --help             Show this help
  -v, --version          Show the installed version

Run "omcli ncdu help" for ncdu snapshot commands.
Run "omcli sidecar help" for Sidecar commands.
Run "omcli iphone help" for iPhone USB commands.
Run "omcli codex help" for Codex recovery commands.
Run "omcli update --help" for self-update commands.
Run "omcli lockscreen help" for lock screen commands.`,
	"codex": `Usage: omcli codex recover

Commands:
  recover                Terminate processes holding Codex thread-writer locks
  help                   Show this help

Use recover only after Codex reports an active writer or thread-lock conflict.`,
	"update": `Usage: omcli update [--check|--beta|--check-beta|--reset]

Without options, downloads and activates the latest stable release under
~/.local/share/omcli. The Homebrew installation remains unchanged.

Options:
  --check  Report whether a newer stable release is available
  --beta   Download and activate the latest beta candidate
  --check-beta  Report whether a different beta candidate is available
  --reset  Remove user-level releases and use the Homebrew version
  -h, --help  Show this help

Set OMCLI_USE_BUNDLED=1 to bypass a user-level release for one command.`,
	"sentry": `Usage: omcli sentry status|test
status   Check local configuration without sending data
test     Send one synthetic event to sentry-smoke
Opt in with ~/.config/omcli/sentry.dsn, OMCLI_SENTRY_DSN_FILE or SENTRY_DSN.
Disable with OMCLI_SENTRY_DISABLED=1.`,
	"sidecar": `Usage: omcli sidecar <command> [device]

Connect and disconnect supported iPads using macOS Sidecar.
Running without a command displays this help and does not change displays.

Commands:
  list                   List reachable Sidecar devices
  connect [DEVICE]       Connect DEVICE, or the only reachable device
  disconnect [DEVICE]    Disconnect DEVICE, or the only connected device
  help                   Show this help

Options:
  -h, --help             Show this help`,
	"iphone": `Usage: omcli iphone ssh [COMMAND [ARGUMENT...]]

Connect to the SSH server on a USB-connected iPhone. The command creates a
temporary localhost:2222 -> iPhone:22 tunnel, runs ssh iphone.jb, and removes
the tunnel when SSH exits.

Commands:
  ssh [COMMAND...]       Open an interactive shell or run a remote command
  help                   Show this help

Options:
  -h, --help             Show this help`,
	"lockscreen": `Usage: omcli lockscreen [--method METHOD]
       omcli lockscreen lock [--method METHOD]
       omcli lockscreen status
       omcli lockscreen doctor

Commands:
  lock                   Lock the screen and confirm the lock took effect (default)
  status                 Report whether the screen is currently locked
  doctor                 Report lock-screen capabilities without changing state
  help                   Show this help

Methods:
  auto                   Select direct or agent, then use display-sleep as fallback
  direct                 Call the login framework in the current session
  agent                  Call direct from a temporary GUI LaunchAgent
  display-sleep          Put the display to sleep
  hotkey                 Post Control-Command-Q (requires Accessibility permission)

Exit status: 0 locked, 1 not locked, 2 usage error, 3 lock unavailable.`,
	"ncdu": `Usage: omcli ncdu <command> [arguments]

Create, read, list, and prune ncdu snapshots.
Running without a command displays this help and does not scan the disk.

Commands:
  dump [DIRECTORY]       Scan DIRECTORY, or the startup volume when omitted
  read [SNAPSHOT|DIRECTORY]
                         Open a snapshot, a directory's latest, or the latest overall
  list                   List managed snapshots, newest first
  prune [--keep N] [--dry-run]
                         Keep the latest N snapshots per target (default: 3)
  help                   Show this help

Options:
  -h, --help             Show this help`,
}
