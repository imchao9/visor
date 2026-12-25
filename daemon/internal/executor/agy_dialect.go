package executor

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"github.com/imchao9/visor/shared/protocol"
)

const agyRetryNotice = "[Antigravity] 模型空输出，正在自动重试..."

func agyEmptyOutput(line string) bool {
	return strings.TrimSpace(line) == "⚠ Model produced invalid output."
}

// EscapeAgyContextSlashCommands protects standalone slash tokens in injected context.
func EscapeAgyContextSlashCommands(context string) string {
	var out strings.Builder
	atBoundary := true
	for offset, char := range context {
		out.WriteRune(char)
		if atBoundary && char == '/' {
			token := context[offset+1:]
			if end := strings.IndexFunc(token, unicode.IsSpace); end >= 0 {
				token = token[:end]
			}
			if token != "" && !strings.ContainsRune(token, '/') {
				out.WriteRune('\u200b')
			}
		}
		atBoundary = unicode.IsSpace(char)
	}
	return out.String()
}

func splitAgyMemory(prompt string) (memory, user string) {
	if !strings.HasPrefix(strings.TrimLeftFunc(prompt, unicode.IsSpace), protocol.MemoryPackBeginMarker) {
		return "", prompt
	}
	head, rest, ok := strings.Cut(prompt, protocol.MemoryPackEndMarker)
	if !ok {
		return "", prompt
	}
	user = strings.TrimLeftFunc(rest, unicode.IsSpace)
	if after, ok := strings.CutPrefix(user, protocol.UserInstructionMarker+"\n"); ok {
		user = after
	}
	return head + protocol.MemoryPackEndMarker, user
}

type agyErrorKind string

const (
	agySessionLost    agyErrorKind = "SessionLost"
	agyPoisoned       agyErrorKind = "PoisonedSession"
	agyStaleModel     agyErrorKind = "StaleModel"
	agyAuthentication agyErrorKind = "AuthenticationRequired"
	agyVerification   agyErrorKind = "VerificationRequired"
	agyQuotaExhausted agyErrorKind = "QuotaExhausted"
	agyProviderError  agyErrorKind = "ProviderError"
)

type agyFailure struct {
	Kind    agyErrorKind
	Message string
	Reset   string
	Model   string
}

var agyResetPattern = regexp.MustCompile(`(?i)(?:resets?|retry|refill)(?: time)?\s*(?:at|in|after|:|=)\s*([^\n".;}]+)`)
var agyAbsoluteResetPattern = regexp.MustCompile(`(?i)(?:resets?|retry|refill)(?: time)?\s*(?:at|in|after|:|=)\s*(\d{4}-\d{2}-\d{2}T[0-9:.+-]+Z?)`)

var agyUnknownModelPattern = regexp.MustCompile(`(?i)(?:unknown|invalid) model(?: id)?[:=]?\s+["']?([a-zA-Z0-9][a-zA-Z0-9._:/+-]*)`)

func classifyAgyError(message string) agyFailure {
	result := agyFailure{Message: strings.TrimSpace(message)}
	lower := strings.ToLower(message)
	if idx := strings.Index(lower, "cloud code assist api error"); idx >= 0 {
		result.Kind = agyProviderError
		if start := strings.IndexByte(message[idx:], '{'); start >= 0 {
			var body struct {
				Error struct {
					Message string `json:"message"`
					Status  string `json:"status"`
				} `json:"error"`
			}
			dec := json.NewDecoder(strings.NewReader(message[idx+start:]))
			if dec.Decode(&body) == nil && body.Error.Message != "" {
				result.Message = body.Error.Message
				lower += " " + strings.ToLower(body.Error.Status+" "+body.Error.Message)
			}
		}
	}
	switch {
	case strings.Contains(lower, "invalid_grant"), strings.Contains(lower, "unauthenticated"),
		strings.Contains(lower, "not logged in"), strings.Contains(lower, "authentication required"), strings.Contains(lower, "http 401"):
		result = agyFailure{Kind: agyAuthentication, Message: "Antigravity 认证失效，请在官方 CLI 中重新登录后手动重试"}
	case strings.Contains(lower, "session not found"):
		result.Kind = agySessionLost
	case strings.Contains(lower, "failed to rebuild agent"), strings.Contains(lower, "corrupted thought signature"),
		strings.Contains(lower, "model_placeholder_"), strings.Contains(lower, "missing plan model"), strings.Contains(lower, "plan model is missing"),
		strings.Contains(lower, "no plan model configured"):
		result.Kind = agyPoisoned
	case strings.Contains(lower, "unknown model"), strings.Contains(lower, "invalid model id"):
		result.Kind = agyStaleModel
	case (strings.Contains(lower, "permission_denied") || strings.Contains(lower, "permission denied")) && strings.Contains(lower, "verif"):
		result.Kind = agyVerification
	case strings.Contains(lower, "quota"), strings.Contains(lower, "rate limit"), strings.Contains(lower, "resource_exhausted"), strings.Contains(lower, "http 429"):
		result.Kind = agyQuotaExhausted
		if match := agyAbsoluteResetPattern.FindStringSubmatch(result.Message); len(match) == 2 {
			result.Reset = match[1]
		} else if match := agyResetPattern.FindStringSubmatch(result.Message); len(match) == 2 {
			result.Reset = strings.TrimSpace(match[1])
		}
	}
	if match := agyUnknownModelPattern.FindStringSubmatch(message); len(match) == 2 {
		result.Model = strings.TrimRight(match[1], ".:")
	}
	return result
}

func (f agyFailure) Error() string {
	switch f.Kind {
	case agyVerification:
		return "Antigravity 账号需要验证：" + f.Message
	case agyQuotaExhausted:
		return "Antigravity quota exceeded：" + f.Message
	default:
		return f.Message
	}
}

func (f agyFailure) recoverable() bool {
	return f.Kind == agySessionLost || f.Kind == agyPoisoned || f.Kind == agyStaleModel
}

var agyModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/+-]{0,127}$`)

type agyOptions struct {
	model, effort, mode string
}

func validatedAgyOptions(task protocol.TaskDispatchPayload) agyOptions {
	var options agyOptions
	if model := strings.TrimSpace(task.Model); agyModelID.MatchString(model) {
		options.model = model
	}
	switch effort := strings.ToLower(strings.TrimSpace(task.Effort)); effort {
	case "none", "low", "medium", "high", "xhigh", "max":
		options.effort = effort
	}
	switch mode := strings.ToLower(strings.TrimSpace(task.Mode)); mode {
	case "accept-edits", "auto", "plan":
		options.mode = mode
	}
	return options
}

func agyResumeID(task protocol.TaskDispatchPayload) string {
	id := strings.TrimSpace(task.ConversationID)
	if task.ForceNewSession || !agyModelID.MatchString(id) || strings.ContainsAny(id, ":/+") {
		return ""
	}
	for _, prefix := range []string{"cli_", "codex_", "claude_", "muse_"} {
		if strings.HasPrefix(id, prefix) {
			return ""
		}
	}
	return id
}

func agyFailureNotice(line string) *agyFailure {
	text := strings.TrimSpace(line)
	lower := strings.ToLower(text)
	framed := strings.HasPrefix(text, "⚠ ")
	if !framed && !strings.HasPrefix(lower, "cloud code assist api error") &&
		!strings.HasPrefix(lower, "session not found:") && !strings.HasPrefix(lower, "failed to rebuild agent:") &&
		!strings.HasPrefix(lower, "agent connection was lost and could not be re-established:") {
		return nil
	}
	failure := classifyAgyError(strings.TrimPrefix(text, "⚠ "))
	if failure.Kind == "" {
		return nil
	}
	return &failure
}
