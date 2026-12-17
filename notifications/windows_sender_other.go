//go:build !windows

package notifications

import (
	"context"
	"errors"
)

// WindowsSender is a platform stub so the application remains buildable off Windows.
type WindowsSender struct {
	appID   string
	baseURL string
}

func NewWindowsSender(appID, baseURL string) *WindowsSender {
	return &WindowsSender{appID: appID, baseURL: baseURL}
}
func (s *WindowsSender) Channel() Channel { return ChannelWindows }
func (s *WindowsSender) Send(context.Context, Message) error {
	return errors.New("Windows notifications are supported only on Windows")
}
