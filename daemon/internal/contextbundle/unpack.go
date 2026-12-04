package contextbundle

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// ErrUnsafeBundle indicates a tar member escapes the extraction root or uses
// a disallowed file type (symlink/hardlink/device).
var ErrUnsafeBundle = errors.New("unsafe context bundle archive")

// UnpackResult is the extracted bundle manifest and its on-disk directory.
type UnpackResult struct {
	Manifest model.BundleManifest
	Dir      string
}

// UnpackTarGz streams a Bundle tar.gz into destRoot with zip-slip and
// symlink protection and a total extracted-byte cap. The archive is expected
// to contain the gazedrop-context/<bundle_id>/ prefix written by PackBundle.
func UnpackTarGz(r io.Reader, destRoot string) (*UnpackResult, error) {
	if err := os.MkdirAll(destRoot, 0o700); err != nil {
		return nil, fmt.Errorf("create bundle staging dir: %w", err)
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("invalid bundle gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	var extracted int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read bundle tar: %w", err)
		}
		name, ok := safeTarName(hdr.Name)
		if !ok {
			return nil, fmt.Errorf("%w: member %q", ErrUnsafeBundle, hdr.Name)
		}
		target := filepath.Join(destRoot, filepath.FromSlash(name))
		if !withinRoot(destRoot, target) {
			return nil, fmt.Errorf("%w: member %q escapes root", ErrUnsafeBundle, hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				return nil, err
			}
			continue
		case tar.TypeReg, tar.TypeRegA:
			// Regular files only: reject symlinks, hardlinks, devices, fifos.
		default:
			return nil, fmt.Errorf("%w: disallowed member type %d for %q", ErrUnsafeBundle, hdr.Typeflag, hdr.Name)
		}

		if hdr.Size < 0 || extracted+hdr.Size > model.BundleMaxExtractBytes {
			return nil, fmt.Errorf("bundle exceeds extraction budget")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, err
		}
		n, copyErr := io.Copy(f, io.LimitReader(tr, hdr.Size))
		closeErr := f.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		extracted += n
	}

	manifestPath, err := findManifest(destRoot)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var man model.BundleManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		return nil, fmt.Errorf("invalid bundle manifest: %w", err)
	}
	if man.Version != model.BundleVersion || strings.TrimSpace(man.BundleID) == "" {
		return nil, fmt.Errorf("unsupported bundle manifest version or missing bundle_id")
	}
	return &UnpackResult{Manifest: man, Dir: filepath.Dir(manifestPath)}, nil
}

func safeTarName(name string) (string, bool) {
	raw := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(filepath.FromSlash(raw)) {
		return "", false
	}
	// Reject traversal segments in the RAW name; filepath.Clean would otherwise
	// normalize them away and hide the attempt.
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", false
		}
	}
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == "." || clean == "" {
		return "", false
	}
	return clean, true
}

func withinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func findManifest(destRoot string) (string, error) {
	pattern := filepath.Join(destRoot, model.BundleTopDir, "*", "agctx.json")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", err
	}
	if len(matches) != 1 {
		// Fall back to a shallow walk for archives without the top prefix.
		var found []string
		_ = filepath.WalkDir(destRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if d.Name() == "agctx.json" {
				found = append(found, path)
			}
			return nil
		})
		if len(found) != 1 {
			return "", fmt.Errorf("bundle manifest not found (matches=%d)", len(matches)+len(found))
		}
		return found[0], nil
	}
	return matches[0], nil
}

// WriteManifest rewrites agctx.json in an extracted bundle directory.
func WriteManifest(dir string, man model.BundleManifest) error {
	raw, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "agctx.json"), append(raw, '\n'), 0o600)
}

// RescrubBundleDir runs the receiver-side second redaction pass over the
// extracted text members, rewrites them in place and appends counts to
// redaction-report.json and agctx.json. It returns the merged report.
func RescrubBundleDir(dir string) (model.BundleRedaction, error) {
	report := model.BundleRedaction{
		RulesVersion:     "gazedrop-redact-2",
		SecretCategories: map[string]int{},
		PIICategories:    map[string]int{},
	}

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		base := d.Name()
		if base == "redaction-report.json" {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(base))
		textMember := ext == ".json" || ext == ".jsonl" || ext == ".md" || ext == ".txt" || ext == ".diff"
		if !textMember {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) > 4<<20 {
			return nil
		}
		sessionFace := strings.HasPrefix(rel, "session/") || base == "agctx.json"
		var clean string
		var secretHits int
		var secretCats map[string]int
		if sessionFace {
			var pii capsule.PIIStats
			clean, secretHits, secretCats, pii = capsule.ScrubSessionText(string(raw))
			report.SecretHits += secretHits
			mergeCounts(report.SecretCategories, secretCats)
			report.PIIHits += pii.Hits
			mergeCounts(report.PIICategories, pii.Categories)
		} else {
			clean, secretHits, secretCats = capsule.ScrubWorkspaceText(string(raw))
			report.SecretHits += secretHits
			mergeCounts(report.SecretCategories, secretCats)
		}
		if clean != string(raw) {
			if err := os.WriteFile(path, []byte(clean), 0o600); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}

	// Merge the sender report preserved in redaction-report.json.
	reportPath := filepath.Join(dir, "redaction-report.json")
	if raw, err := os.ReadFile(reportPath); err == nil {
		var sender model.BundleRedaction
		if json.Unmarshal(raw, &sender) == nil {
			report.SecretHits += sender.SecretHits
			report.PIIHits += sender.PIIHits
			report.FilteredFiles += sender.FilteredFiles
			mergeCounts(report.SecretCategories, sender.SecretCategories)
			mergeCounts(report.PIICategories, sender.PIICategories)
		}
	}
	report.ReceiverAppended = true
	if len(report.SecretCategories) == 0 {
		report.SecretCategories = nil
	}
	if len(report.PIICategories) == 0 {
		report.PIICategories = nil
	}
	reportBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return report, err
	}
	if err := os.WriteFile(reportPath, append(reportBytes, '\n'), 0o600); err != nil {
		return report, err
	}

	// Mirror the merged report into agctx.json.
	manifestPath := filepath.Join(dir, "agctx.json")
	if raw, err := os.ReadFile(manifestPath); err == nil {
		var man model.BundleManifest
		if json.Unmarshal(raw, &man) == nil {
			man.Redaction = report
			b, err := json.MarshalIndent(man, "", "  ")
			if err == nil {
				_ = os.WriteFile(manifestPath, append(b, '\n'), 0o600)
			}
		}
	}
	return report, nil
}
