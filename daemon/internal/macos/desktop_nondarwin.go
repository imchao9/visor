//go:build !darwin

package macos

import (
	"context"
	"errors"

	"github.com/imchao9/visor/shared/protocol"
)

var errDesktop = errors.New("requires macOS desktop integration")

func findNativeInputHelper() string { return "" }
func ActivateAndSendDesktopPromptWithProject(string, string, string, string, []string) error {
	return errDesktop
}
func FrontHandoff(context.Context) Handoff                      { return Handoff{} }
func WatchScreenshots(context.Context, func(ClipboardSnapshot)) {}
func AnswerAntigravityPendingQuestions(_ context.Context, req protocol.AgyConvAnswerReqPayload) protocol.AgyConvAnswerRespPayload {
	return protocol.AgyConvAnswerRespPayload{ConversationID: req.ConversationID, Method: "error", Error: errDesktop.Error()}
}
func PressHotkey(keys []string) error {
	return ExecuteGUIAction(protocol.ComputerUseAction{Action: "hotkey", Keys: keys})
}
