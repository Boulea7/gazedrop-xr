package scan

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func makeTestPNGWithText(t *testing.T, w, h int, c color.RGBA, textKey, textVal string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if textKey == "" {
		return buf.Bytes()
	}
	// Inject a valid PNG tEXt chunk right before IEND.
	raw := buf.Bytes()
	iendIdx := bytes.LastIndex(raw, []byte("IEND")) - 4
	var out bytes.Buffer
	out.Write(raw[:iendIdx])

	payload := append(append([]byte(textKey), 0), []byte(textVal)...)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
	out.Write(lenBuf[:])
	out.WriteString("tEXt")
	out.Write(payload)
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte("tEXt"))
	_, _ = crc.Write(payload)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
	out.Write(crcBuf[:])
	out.Write(raw[iendIdx:])
	return out.Bytes()
}

func TestLocalImageInspectHonestFallbackAndRedaction(t *testing.T) {
	fakeSecret := "sk" + "-ant-api03-abcdefghijklmnopqrstuvwxyz123456"
	pngBytes := makeTestPNGWithText(t, 64, 36, color.RGBA{R: 0, G: 240, B: 255, A: 255}, "Comment", "secret="+fakeSecret)
	b64 := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	analyzer := NewAnalyzer(Options{DisableAutoNet: true})
	res, err := analyzer.Analyze(context.Background(), model.KiroshiScanRequest{
		ImageBase64: b64,
		Hint:        "Workstation monitor",
		Locale:      "en-US",
	})
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if res.AnalyzerBackend != "local-image-inspect" {
		t.Fatalf("expected local-image-inspect backend, got %q", res.AnalyzerBackend)
	}
	if res.EntityName != "Workstation monitor" {
		t.Fatalf("expected hint as entity_name, got %q", res.EntityName)
	}
	if strings.Contains(res.DetectedText, "sk"+"-ant-") || !strings.Contains(res.DetectedText, capsule.RedactedPlaceholder) {
		t.Fatalf("expected secret in PNG metadata to be redacted, got %q", res.DetectedText)
	}
	if len(res.Specs) < 3 {
		t.Fatalf("expected real specs (resolution, format, size, tone), got %+v", res.Specs)
	}
	if !strings.Contains(res.Specs[0].Value, "64 × 36 (16:9)") {
		t.Fatalf("expected exact dimensions & aspect ratio, got %+v", res.Specs[0])
	}
}

func TestOllamaVisionBackend(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "qwen2.5vl:7b"},
			},
		})
	})
	mux.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		dossier := model.KiroshiScanResult{
			EntityName: "Mechanical Keyboard",
			Category:   "Peripheral",
			Confidence: 0.92,
			Summary:    "Compact 75% aluminum mechanical keyboard with cyan backlight.",
			Specs: []model.KiroshiScanSpec{
				{Label: "Layout", Value: "75% ANSI"},
			},
			LoreTags:         []string{"HARDWARE", "INPUT_DEVICE"},
			DetectedText:     "ESC F1",
			SuggestedActions: []string{"Beam dossier to peer"},
		}
		raw, _ := json.Marshal(dossier)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{"content": string(raw)},
		})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	pngBytes := makeTestPNGWithText(t, 16, 16, color.RGBA{R: 20, G: 30, B: 40, A: 255}, "", "")
	analyzer := NewAnalyzer(Options{
		OllamaURL:       ts.URL,
		DisableAutoNet:  true,
		HTTPClient:      ts.Client(),
		ProbeHTTPClient: ts.Client(),
	})

	res, err := analyzer.Analyze(context.Background(), model.KiroshiScanRequest{
		ImageBase64: base64.StdEncoding.EncodeToString(pngBytes),
		Locale:      "en",
	})
	if err != nil {
		t.Fatalf("Ollama analyze failed: %v", err)
	}
	if res.AnalyzerBackend != "ollama:qwen2.5vl:7b" {
		t.Fatalf("expected ollama:qwen2.5vl:7b, got %q", res.AnalyzerBackend)
	}
	if res.EntityName != "Mechanical Keyboard" || res.Confidence != 0.92 {
		t.Fatalf("unexpected dossier: %+v", res)
	}
}

func TestOpenAICompatibleVisionBackend(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": `{"entity_name":"PICO Space Pro","category":"XR Headset","confidence":0.97,"summary":"Spatial computing headset","specs":[{"label":"SoC","value":"Snapdragon XR"}],"lore_tags":["XR","OPTICS"],"detected_text":"PICO","suggested_actions":["Pair via Gaze-Lock"]}`,
					},
				},
			},
		})
	}))
	defer ts.Close()

	pngBytes := makeTestPNGWithText(t, 16, 16, color.RGBA{R: 255, G: 184, B: 0, A: 255}, "", "")
	analyzer := NewAnalyzer(Options{
		OpenAIKey:      "synthetic-test-key",
		OpenAIBaseURL:  ts.URL,
		OpenAIModel:    "gpt-4o-mini",
		DisableAutoNet: true,
		HTTPClient:     ts.Client(),
	})

	res, err := analyzer.Analyze(context.Background(), model.KiroshiScanRequest{
		ImageBase64: base64.StdEncoding.EncodeToString(pngBytes),
		Locale:      "zh-CN",
	})
	if err != nil {
		t.Fatalf("OpenAI analyze failed: %v", err)
	}
	if res.AnalyzerBackend != "openai:gpt-4o-mini" || res.EntityName != "PICO Space Pro" {
		t.Fatalf("unexpected OpenAI scan result: %+v", res)
	}
}
