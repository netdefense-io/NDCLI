// Package browser opens a URL in the user's default browser.
package browser

import (
	"errors"
	"os/exec"
	"runtime"
)

// Open starts the platform's URL opener, with no shell between, and does not
// wait for it. The child's stdin, stdout and stderr are the null device (an
// exec.Cmd's nil default), so it cannot write into a terminal in raw mode.
func Open(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return errors.New("unsupported platform")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
