//go:build !windows

package notifications

import (
	"context"
	"errors"
)

// WindowsSender is a platform stub so the application remains buildable off Windows.
type WindowsSender struct{ appID string }

func NewWindowsSender(appID string) *WindowsSender { return &WindowsSender{appID: appID} }
func (s *WindowsSender) Channel() Channel          { return ChannelWindows }
func (s *WindowsSender) Send(context.Context, Message) error {
	return errors.New("Windows notifications are supported only on Windows")
}
