// Package service makes edc start with the user's session: a systemd user unit on Linux,
// a launch agent on macOS, a logon task on Windows. It never needs administrator rights.
package service

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const label = "io.github.chsotelo.echo-dot-custom"

// Unit is what gets installed.
type Unit struct {
	Exe    string // absolute path of this program
	Config string
	Path   string // PATH, so that claude and the tunnel are found
	Log    string // macOS only
}

// File returns where the service definition goes and what it says; Windows has none.
func (u Unit) File(goos, home string) (file, content string) {
	switch goos {
	case "linux":
		q := func(s string) string {
			return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s) + `"`
		}
		return path.Join(home, ".config/systemd/user/echo-dot-custom.service"), fmt.Sprintf(`[Unit]
Description=Echo Dot Custom: films, videos and your computer by voice
After=network-online.target

[Service]
ExecStart=%s serve -config %s
Environment=%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, q(u.Exe), q(u.Config), strings.ReplaceAll(q("PATH="+u.Path), "$$", "$"))
	case "darwin":
		x := func(s string) string {
			var b strings.Builder
			xml.EscapeText(&b, []byte(s))
			return "<string>" + b.String() + "</string>"
		}
		return path.Join(home, "Library/LaunchAgents", label+".plist"), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key>` + x(label) + `
  <key>ProgramArguments</key><array>` + x(u.Exe) + x("serve") + x("-config") + x(u.Config) + `</array>
  <key>EnvironmentVariables</key><dict><key>PATH</key>` + x(u.Path) + `</dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key>` + x(u.Log) + `
</dict></plist>
`
	}
	return "", ""
}

// commands turn the service on or off.
func (u Unit) commands(goos, file string, on bool) [][]string {
	switch goos {
	case "linux":
		if on {
			return [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "echo-dot-custom.service"}, {"systemctl", "--user", "restart", "echo-dot-custom.service"}}
		}
		return [][]string{{"systemctl", "--user", "disable", "--now", "echo-dot-custom.service"}}
	case "darwin":
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		if on {
			return [][]string{{"launchctl", "bootstrap", domain, file}}
		}
		return [][]string{{"launchctl", "bootout", domain + "/" + label}}
	case "windows":
		if on {
			return [][]string{{"schtasks", "/Create", "/F", "/TN", "EchoDotCustom", "/SC", "ONLOGON", "/TR", fmt.Sprintf(`"%s" serve -config "%s"`, u.Exe, u.Config)}, {"schtasks", "/Run", "/TN", "EchoDotCustom"}}
		}
		return [][]string{{"schtasks", "/End", "/TN", "EchoDotCustom"}, {"schtasks", "/Delete", "/F", "/TN", "EchoDotCustom"}}
	}
	return nil
}

// Install writes the definition and starts the service.
func (u Unit) Install() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	file, content := u.File(runtime.GOOS, home)
	cmds := u.commands(runtime.GOOS, file, true)
	if cmds == nil {
		return fmt.Errorf("no service support on %s: run \"edc serve\" yourself", runtime.GOOS)
	}
	if file != "" {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			return err
		}
	}
	if runtime.GOOS == "darwin" { // bootstrap refuses one that is already loaded
		_ = run(u.commands("darwin", file, false)[0])
	}
	for _, c := range cmds {
		if err := run(c); err != nil {
			return err
		}
	}
	return nil
}

// Uninstall stops the service and removes its definition; settings and state stay.
func (u Unit) Uninstall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	file, _ := u.File(runtime.GOOS, home)
	var last error
	for _, c := range u.commands(runtime.GOOS, file, false) {
		last = run(c)
	}
	if file != "" {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return last
}

func run(argv []string) error {
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", strings.Join(argv, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
