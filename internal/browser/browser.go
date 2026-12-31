// Package browser finds and opens a Chromium browser with its DevTools port on.
package browser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func candidates(goos string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		var out []string
		for _, app := range []string{`BraveSoftware\Brave-Browser\Application\brave.exe`, `Google\Chrome\Application\chrome.exe`, `Microsoft\Edge\Application\msedge.exe`} {
			for _, root := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
				if d := os.Getenv(root); d != "" {
					out = append(out, filepath.Join(d, app))
				}
			}
		}
		return out
	}
	return []string{"brave-browser", "brave", "google-chrome-stable", "google-chrome", "microsoft-edge"}
}

// Find returns the browser to use. Netflix needs one with Widevine, so plain Chromium is out.
func Find(preferred string) (string, error) {
	if preferred != "" {
		return exec.LookPath(preferred)
	}
	for _, c := range candidates(runtime.GOOS) {
		if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
	}
	return "", errors.New("no encontré Brave, Chrome ni Edge; pon su ruta en watch.browser")
}

// Args opens a window of its own. Whoever reaches the DevTools port can act as the person
// signed in, so it gets a separate profile with nothing but Netflix and YouTube in it.
func Args(port int, profile string) []string {
	return []string{
		fmt.Sprintf("--remote-debugging-port=%d", port), "--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required",
		"https://www.netflix.com/browse", "https://www.youtube.com/",
	}
}

// Start opens the browser and leaves it running.
func Start(exe string, port int, profile string) error {
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return err
	}
	cmd := exec.Command(exe, Args(port, profile)...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
