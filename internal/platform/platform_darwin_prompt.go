//go:build darwin

package platform

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// darwinPrompter pops a native macOS caution dialog via osascript.
// Default and cancel buttons are both "Deny" so pressing Enter or Esc
// never accidentally approves a destructive command.
type darwinPrompter struct{}

func (darwinPrompter) Confirm(title, body string, timeout time.Duration) (allow bool, asked bool) {
	secs := int(timeout.Seconds())
	if secs <= 0 {
		secs = 55
	}
	script := fmt.Sprintf(
		`display dialog %s with title %s buttons {"Deny", "Allow"} default button "Deny" cancel button "Deny" with icon caution giving up after %d`,
		applescriptQuote(body),
		applescriptQuote(title),
		secs,
	)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs+5)*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	text := string(out)
	if err != nil {
		// AppleScript error -128 is "User canceled" (clicking Deny / Esc).
		if strings.Contains(text, "(-128)") || strings.Contains(strings.ToLower(text), "user canceled") {
			return false, true
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && ctx.Err() == nil && strings.Contains(text, "button returned:Deny") {
			return false, true
		}
		return false, false
	}
	if strings.Contains(text, "gave up:true") {
		return false, false
	}
	if strings.Contains(text, "button returned:Allow") {
		return true, true
	}
	return false, true
}
