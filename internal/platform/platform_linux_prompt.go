//go:build linux

package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// linuxPrompter displays a desktop Allow/Deny confirmation via zenity
// or kdialog when a graphical session (DISPLAY / WAYLAND_DISPLAY) is
// present. Headless boxes without a display or dialog binary degrade
// immediately to (false, false).
type linuxPrompter struct{}

func (linuxPrompter) Confirm(title, body string, timeout time.Duration) (allow bool, asked bool) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false, false
	}
	secs := int(timeout.Seconds())
	if secs <= 0 {
		secs = 55
	}
	if bin, err := exec.LookPath("zenity"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs+5)*time.Second)
		defer cancel()
		err := exec.CommandContext(ctx, bin,
			"--question",
			"--title="+title,
			"--text="+body,
			"--ok-label=Allow",
			"--cancel-label=Deny",
			"--default-cancel",
			"--no-markup",
			"--timeout="+strconv.Itoa(secs),
		).Run()
		if err == nil {
			return true, true
		}
		if ctx.Err() != nil {
			return false, false
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			switch ee.ExitCode() {
			case 1:
				return false, true // explicit Deny / closed
			case 5:
				return false, false // zenity timeout
			}
		}
		return false, false
	}
	if bin, err := exec.LookPath("kdialog"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs)*time.Second)
		defer cancel()
		err := exec.CommandContext(ctx, bin, "--title", title, "--warningyesno", body).Run()
		if err == nil {
			return true, true
		}
		if ctx.Err() != nil {
			return false, false
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return false, true
		}
		return false, false
	}
	return false, false
}
