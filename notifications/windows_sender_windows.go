//go:build windows

package notifications

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// WindowsSender displays a native Windows toast in the current interactive user session.
type WindowsSender struct{ appID string }

func NewWindowsSender(appID string) *WindowsSender {
	if strings.TrimSpace(appID) == "" {
		appID = "SisFlow"
	}
	return &WindowsSender{appID: appID}
}

func (s *WindowsSender) Channel() Channel { return ChannelWindows }

func (s *WindowsSender) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return fmt.Errorf("windows notification sender is nil")
	}
	title := strings.TrimSpace(msg.Title)
	body := strings.TrimSpace(msg.Body)
	if title == "" && body == "" {
		return fmt.Errorf("windows notification title and body are empty")
	}

	command := buildWindowsToastCommand(s.appID, title, body)
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", command)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("show Windows toast: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
