package scan

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const maxScanImageBytes = 16 << 20 // 16 MiB

// Options configures external/local Vision Language Model endpoints.
// Empty values fall back to environment variables and honest local image inspection.
type Options struct {
	OllamaURL       string
	OllamaModel     string
	LocalVLMURL     string
	LocalVLMModel   string
	OpenAIKey       string
	OpenAIBaseURL   string
	OpenAIModel     string
	GeminiKey       string
	GeminiBaseURL   string
	GeminiModel     string
	DoubaoKey       string
	DoubaoBaseURL   string
	DoubaoModel     string
	DisableAutoNet  bool // when true, skips default localhost Ollama probe unless OllamaURL is set
	HTTPClient      *http.Client
	ProbeHTTPClient *http.Client
}

// Analyzer performs real Kiroshi optical world/object analysis through configured VLM backends
// with an honest local Go image/metadata inspection fallback (zero fake hardcoded scans).
type Analyzer struct {
	opts        Options
	httpClient  *http.Client
	probeClient *http.Client
}

// NewAnalyzer creates a Kiroshi optical analyzer using Options and environment fallbacks.
func NewAnalyzer(opts Options) *Analyzer {
	if opts.OllamaURL == "" && !opts.DisableAutoNet {
		opts.OllamaURL = strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
		if opts.OllamaURL == "" {
			opts.OllamaURL = "http://127.0.0.1:11434"
		}
		if !strings.HasPrefix(opts.OllamaURL, "http://") && !strings.HasPrefix(opts.OllamaURL, "https://") {
			opts.OllamaURL = "http://" + opts.OllamaURL
		}
	}
	if opts.OllamaModel == "" {
		opts.OllamaModel = strings.TrimSpace(os.Getenv("GAZEDROP_OLLAMA_VISION_MODEL"))
	}
	if opts.LocalVLMURL == "" {
		opts.LocalVLMURL = firstNonEmpty(os.Getenv("GAZEDROP_VLM_URL"), os.Getenv("MLX_VLM_URL"))
	}
	if opts.LocalVLMModel == "" {
		opts.LocalVLMModel = firstNonEmpty(os.Getenv("GAZEDROP_VLM_MODEL"), os.Getenv("MLX_VLM_MODEL"))
	}
	if opts.OpenAIKey == "" && !opts.DisableAutoNet {
		opts.OpenAIKey = strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	if opts.OpenAIBaseURL == "" {
		opts.OpenAIBaseURL = firstNonEmpty(os.Getenv("OPENAI_BASE_URL"), "https://api.openai.com/v1")
	}
	if opts.OpenAIModel == "" {
		opts.OpenAIModel = firstNonEmpty(os.Getenv("GAZEDROP_OPENAI_VISION_MODEL"), "gpt-4o-mini")
	}
	if opts.GeminiKey == "" && !opts.DisableAutoNet {
		opts.GeminiKey = strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	}
	if opts.GeminiBaseURL == "" {
		opts.GeminiBaseURL = firstNonEmpty(os.Getenv("GEMINI_BASE_URL"), "https://generativelanguage.googleapis.com")
	}
	if opts.GeminiModel == "" {
		opts.GeminiModel = firstNonEmpty(os.Getenv("GAZEDROP_GEMINI_VISION_MODEL"), "gemini-2.5-flash")
	}
	if opts.DoubaoKey == "" && !opts.DisableAutoNet {
		opts.DoubaoKey = firstNonEmpty(os.Getenv("DOUBAO_API_KEY"), os.Getenv("ARK_API_KEY"))
	}
	if opts.DoubaoBaseURL == "" {
		opts.DoubaoBaseURL = firstNonEmpty(os.Getenv("DOUBAO_BASE_URL"), "https://ark.cn-beijing.volces.com/api/v3")
	}
	if opts.DoubaoModel == "" {
		opts.DoubaoModel = firstNonEmpty(os.Getenv("DOUBAO_VISION_MODEL"), os.Getenv("DOUBAO_VISION_ENDPOINT"))
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 25 * time.Second}
	}
	probeClient := opts.ProbeHTTPClient
	if probeClient == nil {
		probeClient = &http.Client{Timeout: 450 * time.Millisecond}
	}
	return &Analyzer{
		opts:        opts,
		httpClient:  httpClient,
		probeClient: probeClient,
	}
}

// Analyze inspects an image via the best available real Vision backend or local image inspection.
func (a *Analyzer) Analyze(ctx context.Context, req model.KiroshiScanRequest) (model.KiroshiScanResult, error) {
	rawBytes, mimeType, rawB64, err := loadImageBytes(req)
	if err != nil {
		return model.KiroshiScanResult{}, err
	}
	locale := normalizeLocale(req.Locale)
	hint := strings.TrimSpace(req.Hint)

	// 1. Local Ollama VLM (zero-cloud, auto-discovered vision model on 127.0.0.1:11434)
	if a.opts.OllamaURL != "" {
		if res, ok := a.tryOllama(ctx, rawB64, hint, locale); ok {
			return finalizeResult(res), nil
		}
	}

	// 2. Local MLX / OpenAI-compatible VLM endpoint
	if a.opts.LocalVLMURL != "" {
		modelName := firstNonEmpty(a.opts.LocalVLMModel, "local-vlm")
		if res, ok := a.tryOpenAICompatible(ctx, a.opts.LocalVLMURL, "", modelName, "local-vlm:"+modelName, mimeType, rawB64, hint, locale); ok {
			return finalizeResult(res), nil
		}
	}

	// 3. Configured Cloud Vision APIs (OpenAI -> Gemini -> Doubao/Ark)
	if a.opts.OpenAIKey != "" {
		if res, ok := a.tryOpenAICompatible(ctx, a.opts.OpenAIBaseURL, a.opts.OpenAIKey, a.opts.OpenAIModel, "openai:"+a.opts.OpenAIModel, mimeType, rawB64, hint, locale); ok {
			return finalizeResult(res), nil
		}
	}
	if a.opts.GeminiKey != "" {
		if res, ok := a.tryGemini(ctx, mimeType, rawB64, hint, locale); ok {
			return finalizeResult(res), nil
		}
	}
	if a.opts.DoubaoKey != "" && a.opts.DoubaoModel != "" {
		if res, ok := a.tryOpenAICompatible(ctx, a.opts.DoubaoBaseURL, a.opts.DoubaoKey, a.opts.DoubaoModel, "doubao:"+a.opts.DoubaoModel, mimeType, rawB64, hint, locale); ok {
			return finalizeResult(res), nil
		}
	}

	// 4. Honest local Go image inspection fallback (dimensions, format, pixel palette, PNG/EXIF metadata, hint).
	return finalizeResult(a.localImageInspect(rawBytes, mimeType, hint, locale)), nil
}

func loadImageBytes(req model.KiroshiScanRequest) ([]byte, string, string, error) {
	b64 := strings.TrimSpace(req.ImageBase64)
	var mimeHint string
	if b64 != "" {
		if strings.HasPrefix(b64, "data:") {
			if comma := strings.IndexByte(b64, ','); comma > 0 {
				meta := b64[5:comma]
				if semi := strings.IndexByte(meta, ';'); semi > 0 {
					mimeHint = strings.TrimSpace(meta[:semi])
				}
				b64 = strings.TrimSpace(b64[comma+1:])
			}
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(b64)
			if err != nil {
				return nil, "", "", fmt.Errorf("invalid image_base64: %w", err)
			}
		}
		if len(raw) == 0 {
			return nil, "", "", errors.New("image_base64 decoded to 0 bytes")
		}
		if len(raw) > maxScanImageBytes {
			return nil, "", "", fmt.Errorf("image exceeds %d byte limit", maxScanImageBytes)
		}
		if mimeHint == "" {
			mimeHint = http.DetectContentType(raw)
		}
		return raw, mimeHint, base64.StdEncoding.EncodeToString(raw), nil
	}

	if p := strings.TrimSpace(req.ImagePath); p != "" {
		info, err := os.Stat(p)
		if err != nil {
			return nil, "", "", fmt.Errorf("read image_path: %w", err)
		}
		if info.IsDir() {
			return nil, "", "", errors.New("image_path points to a directory")
		}
		if info.Size() > maxScanImageBytes {
			return nil, "", "", fmt.Errorf("image exceeds %d byte limit", maxScanImageBytes)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, "", "", err
		}
		if len(raw) == 0 {
			return nil, "", "", errors.New("image file is empty")
		}
		return raw, http.DetectContentType(raw), base64.StdEncoding.EncodeToString(raw), nil
	}

	return nil, "", "", errors.New("image_base64 or image_path is required")
}

func buildVisionPrompt(hint, locale string) string {
	lang := "Simplified Chinese (zh-CN)"
	if !isChinese(locale) {
		lang = "English"
	}
	hintClause := ""
	if hint != "" {
		hintClause = fmt.Sprintf(" User focus hint: %q.", hint)
	}
	return fmt.Sprintf(
		`You are a Kiroshi optical hardware & real-world object scanner. Inspect the image objectively and respond with ONLY a single JSON object (no markdown fences) in %s using exact keys: `+
			`{"entity_name": string, "category": string, "confidence": number (0.0-1.0), "summary": string, "specs": [{"label": string, "value": string}], "lore_tags": [string], "detected_text": string, "suggested_actions": [string]}. `+
			`Be truthful and factual; never invent hidden details not visible in the image.%s`,
		lang, hintClause,
	)
}

func (a *Analyzer) tryOllama(ctx context.Context, rawB64, hint, locale string) (model.KiroshiScanResult, bool) {
	base := strings.TrimRight(a.opts.OllamaURL, "/")
	modelName := a.opts.OllamaModel
	if modelName == "" {
		detected, ok := a.detectOllamaVisionModel(ctx, base)
		if !ok {
			return model.KiroshiScanResult{}, false
		}
		modelName = detected
	}

	payload := map[string]any{
		"model":  modelName,
		"stream": false,
		"format": "json",
		"messages": []map[string]any{
			{
				"role":    "user",
				"content": buildVisionPrompt(hint, locale),
				"images":  []string{rawB64},
			},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/chat", bytes.NewReader(rawBody))
	if err != nil {
		return model.KiroshiScanResult{}, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return model.KiroshiScanResult{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.KiroshiScanResult{}, false
	}
	var out struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&out); err != nil {
		return model.KiroshiScanResult{}, false
	}
	parsed, ok := parseVisionJSON(out.Message.Content)
	if !ok {
		return model.KiroshiScanResult{}, false
	}
	parsed.AnalyzerBackend = "ollama:" + modelName
	return parsed, true
}

func (a *Analyzer) detectOllamaVisionModel(ctx context.Context, base string) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/tags", nil)
	if err != nil {
		return "", false
	}
	resp, err := a.probeClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&tags); err != nil {
		return "", false
	}
	visionHints := []string{"qwen2.5vl", "qwen3-vl", "qwen2-vl", "llama3.2-vision", "minicpm-v", "llava", "gemma3", "moondream", "pixtral", "internvl", "vision", "-vl"}
	for _, pref := range visionHints {
		for _, m := range tags.Models {
			if strings.Contains(strings.ToLower(m.Name), pref) {
				return m.Name, true
			}
		}
	}
	return "", false
}

func (a *Analyzer) tryOpenAICompatible(ctx context.Context, baseURL, apiKey, modelName, backendLabel, mimeType, rawB64, hint, locale string) (model.KiroshiScanResult, bool) {
	endpoint := strings.TrimRight(baseURL, "/") + "/chat/completions"
	dataURI := fmt.Sprintf("data:%s;base64,%s", mimeType, rawB64)
	payload := map[string]any{
		"model": modelName,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": buildVisionPrompt(hint, locale)},
					{"type": "image_url", "image_url": map[string]any{"url": dataURI}},
				},
			},
		},
		"temperature": 0.2,
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return model.KiroshiScanResult{}, false
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return model.KiroshiScanResult{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.KiroshiScanResult{}, false
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return model.KiroshiScanResult{}, false
	}
	parsed, ok := parseVisionJSON(out.Choices[0].Message.Content)
	if !ok {
		return model.KiroshiScanResult{}, false
	}
	parsed.AnalyzerBackend = backendLabel
	return parsed, true
}

func (a *Analyzer) tryGemini(ctx context.Context, mimeType, rawB64, hint, locale string) (model.KiroshiScanResult, bool) {
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s",
		strings.TrimRight(a.opts.GeminiBaseURL, "/"), a.opts.GeminiModel, a.opts.GeminiKey)
	payload := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]any{
					{"text": buildVisionPrompt(hint, locale)},
					{"inline_data": map[string]any{"mime_type": mimeType, "data": rawB64}},
				},
			},
		},
		"generationConfig": map[string]any{
			"responseMimeType": "application/json",
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return model.KiroshiScanResult{}, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return model.KiroshiScanResult{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.KiroshiScanResult{}, false
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&out); err != nil || len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return model.KiroshiScanResult{}, false
	}
	parsed, ok := parseVisionJSON(out.Candidates[0].Content.Parts[0].Text)
	if !ok {
		return model.KiroshiScanResult{}, false
	}
	parsed.AnalyzerBackend = "gemini:" + a.opts.GeminiModel
	return parsed, true
}

func parseVisionJSON(raw string) (model.KiroshiScanResult, bool) {
	s := strings.TrimSpace(raw)
	if start := strings.IndexByte(s, '{'); start >= 0 {
		if end := strings.LastIndexByte(s, '}'); end > start {
			s = s[start : end+1]
		}
	}
	var res model.KiroshiScanResult
	if err := json.Unmarshal([]byte(s), &res); err != nil {
		return model.KiroshiScanResult{}, false
	}
	if strings.TrimSpace(res.EntityName) == "" && strings.TrimSpace(res.Summary) == "" {
		return model.KiroshiScanResult{}, false
	}
	return res, true
}

func (a *Analyzer) localImageInspect(raw []byte, mimeType, hint, locale string) model.KiroshiScanResult {
	zh := isChinese(locale)
	cfg, format, cfgErr := image.DecodeConfig(bytes.NewReader(raw))
	sum := sha256.Sum256(raw)
	shortHash := hex.EncodeToString(sum[:4])

	var avgHex string
	var lumaLabel string
	if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
		avgHex, lumaLabel = sampleDominantTone(img, zh)
	}

	metaNotes := extractEmbeddedTextMetadata(raw, format)
	detectedParts := make([]string, 0, len(metaNotes)+1)
	if hint != "" {
		detectedParts = append(detectedParts, hint)
	}
	detectedParts = append(detectedParts, metaNotes...)
	detectedText := strings.Join(detectedParts, " | ")

	var specs []model.KiroshiScanSpec
	if cfgErr == nil && cfg.Width > 0 && cfg.Height > 0 {
		if zh {
			specs = append(specs,
				model.KiroshiScanSpec{Label: "分辨率", Value: fmt.Sprintf("%d × %d (%s)", cfg.Width, cfg.Height, aspectLabel(cfg.Width, cfg.Height))},
				model.KiroshiScanSpec{Label: "图像格式", Value: strings.ToUpper(format) + " (" + mimeType + ")"},
			)
		} else {
			specs = append(specs,
				model.KiroshiScanSpec{Label: "Resolution", Value: fmt.Sprintf("%d × %d (%s)", cfg.Width, cfg.Height, aspectLabel(cfg.Width, cfg.Height))},
				model.KiroshiScanSpec{Label: "Format", Value: strings.ToUpper(format) + " (" + mimeType + ")"},
			)
		}
	} else {
		if zh {
			specs = append(specs, model.KiroshiScanSpec{Label: "载荷类型", Value: mimeType})
		} else {
			specs = append(specs, model.KiroshiScanSpec{Label: "Payload Type", Value: mimeType})
		}
	}

	if zh {
		specs = append(specs, model.KiroshiScanSpec{Label: "体积 / 指纹", Value: fmt.Sprintf("%.1f KB · sha256:%s", float64(len(raw))/1024.0, shortHash)})
	} else {
		specs = append(specs, model.KiroshiScanSpec{Label: "Size / Digest", Value: fmt.Sprintf("%.1f KB · sha256:%s", float64(len(raw))/1024.0, shortHash)})
	}

	if avgHex != "" {
		if zh {
			specs = append(specs, model.KiroshiScanSpec{Label: "主色调 / 亮度", Value: fmt.Sprintf("%s (%s)", avgHex, lumaLabel)})
		} else {
			specs = append(specs, model.KiroshiScanSpec{Label: "Dominant Tone", Value: fmt.Sprintf("%s (%s)", avgHex, lumaLabel)})
		}
	}
	if len(metaNotes) > 0 {
		if zh {
			specs = append(specs, model.KiroshiScanSpec{Label: "嵌入元数据", Value: strings.Join(metaNotes, "; ")})
		} else {
			specs = append(specs, model.KiroshiScanSpec{Label: "Embedded Metadata", Value: strings.Join(metaNotes, "; ")})
		}
	}

	entityName := hint
	category := "optical-capture"
	confidence := 0.42
	if cfgErr == nil {
		confidence = 0.65
	}

	var summary string
	var tags []string
	var actions []string

	if zh {
		if entityName == "" {
			if cfgErr == nil {
				entityName = fmt.Sprintf("光学捕获帧 (%s %d×%d)", strings.ToUpper(format), cfg.Width, cfg.Height)
			} else {
				entityName = "未知视觉捕获载荷"
			}
		}
		category = "本地光学检视"
		summary = fmt.Sprintf(
			"已完成本地像素与元数据检视（未检测到本地 Ollama VLM 或云端视觉 API Key，未臆测物体名称）。体积 %.1f KB，指纹 %s。配置本地 Ollama 视觉模型（如 qwen2.5vl）或 OPENAI_API_KEY / GEMINI_API_KEY / DOUBAO_API_KEY 后即可开启完整语义识别。",
			float64(len(raw))/1024.0, shortHash,
		)
		tags = []string{"LOCAL_INSPECT", "ZERO_HALLUCINATION", strings.ToUpper(firstNonEmpty(format, "RAW"))}
		actions = []string{
			"将扫描档案投送给已锁定好友",
			"打包为 Agent 上下文并派发给本地 Agent",
			"安装本地 Ollama VLM (ollama pull qwen2.5vl) 启用实时语义扫描",
		}
	} else {
		if entityName == "" {
			if cfgErr == nil {
				entityName = fmt.Sprintf("Optical Capture (%s %dx%d)", strings.ToUpper(format), cfg.Width, cfg.Height)
			} else {
				entityName = "Unclassified Optical Payload"
			}
		}
		category = "local-optical-inspect"
		summary = fmt.Sprintf(
			"Completed honest local image & metadata inspection (no local Ollama VLM or Vision API key configured; no object identity fabricated). Payload %.1f KB, digest %s. Configure Ollama vision (e.g. qwen2.5vl) or OPENAI_API_KEY / GEMINI_API_KEY / DOUBAO_API_KEY for semantic object recognition.",
			float64(len(raw))/1024.0, shortHash,
		)
		tags = []string{"LOCAL_INSPECT", "ZERO_HALLUCINATION", strings.ToUpper(firstNonEmpty(format, "RAW"))}
		actions = []string{
			"Beam scan dossier to locked peer",
			"Dispatch scan capsule to local AI Agent",
			"Run `ollama pull qwen2.5vl` or set Vision API key for semantic VLM scans",
		}
	}

	return model.KiroshiScanResult{
		EntityName:       entityName,
		Category:         category,
		Confidence:       confidence,
		Summary:          summary,
		Specs:            specs,
		LoreTags:         tags,
		DetectedText:     detectedText,
		SuggestedActions: actions,
		AnalyzerBackend:  "local-image-inspect",
	}
}

func finalizeResult(res model.KiroshiScanResult) model.KiroshiScanResult {
	if res.ID == "" {
		res.ID = newScanID()
	}
	res.Summary, _ = capsule.RedactText(res.Summary)
	res.DetectedText, _ = capsule.RedactText(res.DetectedText)
	if res.Specs == nil {
		res.Specs = []model.KiroshiScanSpec{}
	}
	for i := range res.Specs {
		res.Specs[i].Value, _ = capsule.RedactText(res.Specs[i].Value)
	}
	if res.LoreTags == nil {
		res.LoreTags = []string{}
	}
	if res.SuggestedActions == nil {
		res.SuggestedActions = []string{}
	}
	if res.Confidence < 0 {
		res.Confidence = 0
	}
	if res.Confidence > 1 {
		res.Confidence = 1
	}
	return res
}

func sampleDominantTone(img image.Image, zh bool) (string, string) {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return "", ""
	}
	stepX := maxInt(1, w/16)
	stepY := maxInt(1, h/16)
	var sumR, sumG, sumB, count float64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			sumR += float64(r >> 8)
			sumG += float64(g >> 8)
			sumB += float64(bl >> 8)
			count++
		}
	}
	if count == 0 {
		return "", ""
	}
	avgR := uint8(math.Round(sumR / count))
	avgG := uint8(math.Round(sumG / count))
	avgB := uint8(math.Round(sumB / count))
	luma := 0.299*float64(avgR) + 0.587*float64(avgG) + 0.114*float64(avgB)
	var tone string
	switch {
	case luma < 75:
		if zh {
			tone = "暗场/低照度"
		} else {
			tone = "low-key dark"
		}
	case luma > 185:
		if zh {
			tone = "高光/明亮"
		} else {
			tone = "high-key bright"
		}
	default:
		if zh {
			tone = "均衡照度"
		} else {
			tone = "balanced exposure"
		}
	}
	return fmt.Sprintf("#%02X%02X%02X", avgR, avgG, avgB), tone
}

// extractEmbeddedTextMetadata safely inspects PNG tEXt chunks (no external deps).
func extractEmbeddedTextMetadata(raw []byte, format string) []string {
	if format != "png" || len(raw) < 16 {
		return nil
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	if !bytes.Equal(raw[:8], pngSig) {
		return nil
	}
	var notes []string
	offset := 8
	for offset+12 <= len(raw) && len(notes) < 4 {
		chunkLen := int(binary.BigEndian.Uint32(raw[offset : offset+4]))
		chunkType := string(raw[offset+4 : offset+8])
		dataStart := offset + 8
		dataEnd := dataStart + chunkLen
		if chunkLen < 0 || dataEnd+4 > len(raw) {
			break
		}
		if chunkType == "tEXt" && chunkLen > 0 && chunkLen <= 512 {
			chunk := raw[dataStart:dataEnd]
			if nul := bytes.IndexByte(chunk, 0); nul > 0 && nul+1 < len(chunk) {
				k := strings.TrimSpace(string(chunk[:nul]))
				v := strings.TrimSpace(string(chunk[nul+1:]))
				if k != "" && v != "" {
					cleanVal, _ := capsule.RedactText(v)
					notes = append(notes, fmt.Sprintf("%s=%s", k, cleanVal))
				}
			}
		}
		offset = dataEnd + 4
	}
	return notes
}

func aspectLabel(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	g := gcd(w, h)
	rw := w / g
	rh := h / g
	if rw <= 32 && rh <= 32 {
		return fmt.Sprintf("%d:%d", rw, rh)
	}
	return fmt.Sprintf("%.2f:1", float64(w)/float64(h))
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a == 0 {
		return 1
	}
	return a
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func normalizeLocale(locale string) string {
	l := strings.TrimSpace(locale)
	if l == "" {
		return "zh-CN"
	}
	return l
}

func isChinese(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func newScanID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "scan-" + hex.EncodeToString(b)
}
