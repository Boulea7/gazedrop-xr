package contextbundle

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const truncationMarker = "…[truncated]"

// truncateRunes caps s at max runes and appends a marker when cut.
func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	cut := max - utf8.RuneCountInString(truncationMarker)
	if cut < 1 {
		cut = max
	}
	if cut > len(runes) {
		cut = len(runes)
	}
	return string(runes[:cut]) + truncationMarker
}

func truncateBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	cut := max - len(truncationMarker)
	if cut < 0 {
		cut = max
	}
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + truncationMarker
}

// ExtractSession reads the selected native transcript and returns the last
// messageLimit normalized messages (already windowed, Seq keeps the original
// extraction ordinal) plus any runtime compaction summary text.
func ExtractSession(_ context.Context, ref model.SessionRef, messageLimit int) ([]model.BundleMessage, string, error) {
	limit := messageLimit
	if limit <= 0 {
		limit = model.BundleDefaultMessages
	}
	if limit > model.BundleMaxMessages {
		limit = model.BundleMaxMessages
	}
	var (
		msgs      []model.BundleMessage
		compacted string
		err       error
	)
	switch ref.Runtime {
	case RuntimeClaude:
		msgs, compacted, err = extractClaudeMessages(ref.TranscriptPath)
	case RuntimeCodex:
		msgs, compacted, err = extractCodexMessages(ref.TranscriptPath)
	case RuntimeAntigravity:
		// Best effort: detect the on-disk shape instead of guessing a schema.
		msgs, compacted, err = extractClaudeMessages(ref.TranscriptPath)
		if err == nil && len(msgs) == 0 {
			msgs, compacted, err = extractCodexMessages(ref.TranscriptPath)
		}
	default:
		return nil, "", ErrSessionNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	return msgs, compacted, nil
}

// ScrubMessages applies the Bundle redaction pipeline in place to every text
// field of the normalized messages and returns accumulated report counts.
func ScrubMessages(msgs []model.BundleMessage, acc *redactionAccumulator) {
	for i := range msgs {
		m := &msgs[i]
		m.Text = acc.scrubSession(m.Text)
		for j := range m.ToolCalls {
			tc := &m.ToolCalls[j]
			tc.ArgsRedacted = acc.scrubSession(tc.ArgsRedacted)
			tc.ResultExcerpt = acc.scrubSession(tc.ResultExcerpt)
		}
	}
}

// ---- Claude Code normalization --------------------------------------------

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
}

type claudeMessageEnvelope struct {
	Role    string        `json:"role"`
	Content []claudeBlock `json:"content"`
}

type claudeLine struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	UUID      string          `json:"uuid"`
	Message   json.RawMessage `json:"message"`
}

type callRef struct {
	msgIdx  int
	callIdx int
}

func extractClaudeMessages(path string) ([]model.BundleMessage, string, error) {
	var msgs []model.BundleMessage
	callIndex := make(map[string]callRef)
	seq := 0
	err := scanJSONL(path, func(line []byte) error {
		var rec claudeLine
		if !parseJSONLine(line, &rec) || len(rec.Message) == 0 {
			return nil
		}
		var env claudeMessageEnvelope
		if json.Unmarshal(rec.Message, &env) != nil {
			// Content may be a plain string in some records.
			var plain struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}
			if json.Unmarshal(rec.Message, &plain) != nil || plain.Content == "" {
				return nil
			}
			env.Role = plain.Role
			env.Content = nil
			msgs = append(msgs, model.BundleMessage{Seq: nextSeq(&seq), TS: rec.Timestamp, Role: normalizeRole(plain.Role), Text: truncateRunes(plain.Content, model.BundleMaxMessageBytes), SourceRef: rec.UUID})
			return nil
		}
		switch env.Role {
		case "assistant":
			var textParts []string
			var calls []model.BundleToolCall
			for _, b := range env.Content {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						textParts = append(textParts, b.Text)
					}
				case "tool_use":
					args := compactJSON(b.Input)
					calls = append(calls, model.BundleToolCall{
						Name:         b.Name,
						ArgsRedacted: truncateRunes(args, 4096),
					})
				}
			}
			if len(textParts) == 0 && len(calls) == 0 {
				return nil // thinking-only / empty assistant record
			}
			msg := model.BundleMessage{
				Seq:       nextSeq(&seq),
				TS:        rec.Timestamp,
				Role:      "assistant",
				Text:      truncateRunes(strings.Join(textParts, "\n"), model.BundleMaxMessageBytes),
				ToolCalls: calls,
				SourceRef: rec.UUID,
			}
			msgs = append(msgs, msg)
			msgIdx := len(msgs) - 1
			for i := range calls {
				bi := blockIndexOfToolUse(env.Content, i)
				if bi < 0 {
					continue
				}
				if blockID := env.Content[bi].ID; blockID != "" {
					callIndex[blockID] = callRef{msgIdx: msgIdx, callIdx: i}
				}
			}
		case "user":
			var textParts []string
			var orphanResults []string
			for _, b := range env.Content {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						textParts = append(textParts, b.Text)
					}
				case "tool_result":
					resultText := blockContentText(b.Content)
					resultText = truncateRunes(resultText, model.BundleToolResultBytes)
					if ref, ok := callIndex[b.ToolUseID]; ok {
						msgs[ref.msgIdx].ToolCalls[ref.callIdx].ResultExcerpt = resultText
					} else if strings.TrimSpace(resultText) != "" {
						orphanResults = append(orphanResults, resultText)
					}
				}
			}
			if len(textParts) > 0 {
				msgs = append(msgs, model.BundleMessage{
					Seq: nextSeq(&seq), TS: rec.Timestamp, Role: "user",
					Text: truncateRunes(strings.Join(textParts, "\n"), model.BundleMaxMessageBytes), SourceRef: rec.UUID,
				})
			}
			for _, r := range orphanResults {
				msgs = append(msgs, model.BundleMessage{
					Seq: nextSeq(&seq), TS: rec.Timestamp, Role: "tool",
					Text: r, SourceRef: rec.UUID,
				})
			}
		case "system":
			text := strings.Join(blockTexts(env.Content), "\n")
			if strings.TrimSpace(text) == "" {
				return nil
			}
			msgs = append(msgs, model.BundleMessage{
				Seq: nextSeq(&seq), TS: rec.Timestamp, Role: "system",
				Text: truncateRunes(text, model.BundleMaxMessageBytes), SourceRef: rec.UUID,
			})
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return msgs, "", nil
}

func blockIndexOfToolUse(blocks []claudeBlock, callOrdinal int) int {
	seen := 0
	for i, b := range blocks {
		if b.Type == "tool_use" {
			if seen == callOrdinal {
				return i
			}
			seen++
		}
	}
	return -1
}

func blockTexts(blocks []claudeBlock) []string {
	var out []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			out = append(out, b.Text)
		}
	}
	return out
}

// blockContentText renders a tool_result content payload (string or blocks).
func blockContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []claudeBlock
	if json.Unmarshal(raw, &blocks) == nil {
		return strings.Join(blockTexts(blocks), "\n")
	}
	// Codex-style list of {type,text} blocks shares the shape above.
	return string(raw)
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

func normalizeRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "assistant":
		return "assistant"
	case "system", "developer":
		return "system"
	case "tool":
		return "tool"
	default:
		return "user"
	}
}

func nextSeq(seq *int) int {
	*seq++
	return *seq
}

// ---- Codex normalization --------------------------------------------------

type codexLine struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

type codexResponsePayload struct {
	Type      string              `json:"type"`
	Role      string              `json:"role"`
	ID        string              `json:"id"`
	CallID    string              `json:"call_id"`
	Name      string              `json:"name"`
	Arguments string              `json:"arguments"`
	Input     string              `json:"input"`
	Output    json.RawMessage     `json:"output"`
	Content   []codexContentBlock `json:"content"`
	Message   string              `json:"message"`
}

func extractCodexMessages(path string) ([]model.BundleMessage, string, error) {
	var msgs []model.BundleMessage
	var compacted []string
	callIndex := make(map[string]callRef)
	seq := 0
	err := scanJSONL(path, func(line []byte) error {
		var rec codexLine
		if !parseJSONLine(line, &rec) {
			return nil
		}
		if rec.Type == "compacted" {
			var p codexResponsePayload
			if json.Unmarshal(rec.Payload, &p) == nil && strings.TrimSpace(p.Message) != "" {
				compacted = append(compacted, p.Message)
			}
			return nil
		}
		if rec.Type != "response_item" {
			return nil
		}
		var p codexResponsePayload
		if json.Unmarshal(rec.Payload, &p) != nil {
			return nil
		}
		switch p.Type {
		case "message":
			if p.Role == "developer" {
				return nil // runtime system prompt boilerplate, not conversation
			}
			text := joinCodexBlocks(p.Content)
			if strings.TrimSpace(text) == "" {
				return nil
			}
			role := normalizeRole(p.Role)
			if p.Role == "assistant" {
				role = "assistant"
			}
			msgs = append(msgs, model.BundleMessage{
				Seq: nextSeq(&seq), TS: rec.Timestamp, Role: role,
				Text: truncateRunes(text, model.BundleMaxMessageBytes), SourceRef: p.ID,
			})
		case "agent_message":
			text := joinCodexBlocks(p.Content)
			if strings.TrimSpace(text) == "" {
				return nil
			}
			msgs = append(msgs, model.BundleMessage{
				Seq: nextSeq(&seq), TS: rec.Timestamp, Role: "assistant",
				Text: truncateRunes(text, model.BundleMaxMessageBytes), SourceRef: p.ID,
			})
		case "function_call", "custom_tool_call":
			args := p.Arguments
			if args == "" {
				args = p.Input
			}
			tc := model.BundleToolCall{
				Name:         p.Name,
				ArgsRedacted: truncateRunes(compactJSON(json.RawMessage(args)), 4096),
			}
			msg := model.BundleMessage{
				Seq: nextSeq(&seq), TS: rec.Timestamp, Role: "assistant",
				ToolCalls: []model.BundleToolCall{tc}, SourceRef: p.ID,
			}
			msgs = append(msgs, msg)
			id := p.CallID
			if id == "" {
				id = p.ID
			}
			if id != "" {
				callIndex[id] = callRef{msgIdx: len(msgs) - 1, callIdx: 0}
			}
		case "function_call_output", "custom_tool_call_output":
			result := codexOutputText(p.Output)
			result = truncateRunes(result, model.BundleToolResultBytes)
			id := p.CallID
			if id == "" {
				id = p.ID
			}
			if ref, ok := callIndex[id]; ok {
				msgs[ref.msgIdx].ToolCalls[ref.callIdx].ResultExcerpt = result
			} else if strings.TrimSpace(result) != "" {
				msgs = append(msgs, model.BundleMessage{
					Seq: nextSeq(&seq), TS: rec.Timestamp, Role: "tool",
					Text: result, SourceRef: p.ID,
				})
			}
		case "reasoning":
			// Model reasoning is deliberately excluded from Bundles.
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return msgs, strings.Join(compacted, "\n\n"), nil
}

func joinCodexBlocks(blocks []codexContentBlock) string {
	var parts []string
	for _, b := range blocks {
		if strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func codexOutputText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []codexContentBlock
	if json.Unmarshal(raw, &blocks) == nil {
		return joinCodexBlocks(blocks)
	}
	var items []any
	if json.Unmarshal(raw, &items) == nil {
		var parts []string
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					parts = append(parts, t)
				}
			} else if s, ok := it.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

// scanGenericTranscript is the Antigravity best-effort path: it reuses the
// Claude/Codex normalizers and reports a ref only when messages were found.
func scanGenericTranscript(path, runtime string) (model.SessionRef, bool) {
	ref := model.SessionRef{Runtime: runtime, SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), TranscriptPath: path}
	msgs, _, err := extractClaudeMessages(path)
	if err != nil || len(msgs) == 0 {
		msgs, _, err = extractCodexMessages(path)
	}
	if err != nil || len(msgs) == 0 {
		return model.SessionRef{}, false
	}
	ref.MessageCount = len(msgs)
	if len(msgs) > 0 {
		ref.Title = truncateRunes(strings.TrimSpace(firstMessageText(msgs)), 80)
		ref.LastActivityAt = msgs[len(msgs)-1].TS
	}
	return ref, true
}

func firstMessageText(msgs []model.BundleMessage) string {
	for _, m := range msgs {
		if m.Role == "user" && strings.TrimSpace(m.Text) != "" {
			return m.Text
		}
	}
	if len(msgs) > 0 {
		return msgs[0].Text
	}
	return ""
}
