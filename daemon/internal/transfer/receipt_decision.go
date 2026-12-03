package transfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const maxSaveCollisions = 10000

var scratchName = regexp.MustCompile(`^\.gazedrop-save-[0-9a-f]{32}\.part$`)

func (r storedReceipt) destination(dir string) string {
	name := r.Filename
	if r.Collision != 0 {
		ext := filepath.Ext(name)
		name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), r.Collision, ext)
	}
	return filepath.Join(dir, name)
}

func sameRegularFile(a, b string) bool {
	first, e1 := os.Lstat(a)
	second, e2 := os.Lstat(b)
	return e1 == nil && e2 == nil && first.Mode().IsRegular() && second.Mode().IsRegular() && os.SameFile(first, second)
}

func (m *Manager) decideRecovered(r storedReceipt, save bool) (model.TransferRecord, error) {
	if !time.Now().Before(r.Received.Add(receiptRetention)) {
		return r.localRecord(m), errors.New("this file receipt expired")
	}
	if r.State == "saving" {
		var err error
		r, err = m.reconcileSave(r)
		if err != nil {
			return model.TransferRecord{}, err
		}
	}
	if !r.pending() {
		rec := r.localRecord(m)
		if prev, ok := m.Get(r.ID); ok {
			rec = prev
		}
		if (r.State == "saved") == save {
			return rec, nil
		}
		return rec, errors.New("the receiver already made a different decision")
	}
	if !save {
		return m.finishDecision(r, false)
	}
	if err := m.verifyStaged(r); err != nil {
		return r.localRecord(m), err
	}
	if err := os.MkdirAll(m.opts.DownloadsDir, 0o755); err != nil {
		return r.localRecord(m), err
	}
	return m.publishApproved(r)
}

func (m *Manager) saveIntent(r storedReceipt) error {
	if err := m.writeReceipt(r); err != nil {
		return err
	}
	m.setRecovered(r)
	return nil
}

func (m *Manager) publishApproved(r storedReceipt) (model.TransferRecord, error) {
	stage := filepath.Join(m.receiptDir(), r.Stage)
	r.State = "saving"
	for ; r.Collision <= maxSaveCollisions; r.Collision++ {
		dest := r.destination(m.opts.DownloadsDir)
		if _, err := os.Lstat(dest); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return r.localRecord(m), err
		}
		if err := m.saveIntent(r); err != nil {
			return r.localRecord(m), err
		}
		source := stage
		if r.Scratch != "" {
			source = filepath.Join(m.opts.DownloadsDir, r.Scratch)
		}
		err := os.Link(source, dest)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil && r.Scratch == "" {
			// Cross-volume or linkless destination. Complete and sync a private
			// copy beside the destination before exposing the chosen filename.
			var nonce [16]byte
			if _, err := rand.Read(nonce[:]); err != nil {
				return r.localRecord(m), err
			}
			r.Scratch = fmt.Sprintf(".gazedrop-save-%x.part", nonce)
			if err := m.saveIntent(r); err != nil {
				return r.localRecord(m), err
			}
			source = filepath.Join(m.opts.DownloadsDir, r.Scratch)
			if err := verifiedCopy(stage, source, r.Size, r.Digest); err != nil {
				if errors.Is(err, os.ErrExist) {
					// The exclusive create did not create this entry. Leave it alone.
					r.State, r.Scratch, r.Collision = "pending", "", 0
					if journalErr := m.saveIntent(r); journalErr != nil {
						return r.localRecord(m), journalErr
					}
				}
				return r.localRecord(m), err
			}
			info, err := os.Lstat(source)
			if err != nil {
				return r.localRecord(m), err
			}
			r.Witness = fileIdentity(info)
			if err := m.saveIntent(r); err != nil {
				return r.localRecord(m), err
			}
			err = os.Link(source, dest)
			if errors.Is(err, os.ErrExist) {
				continue
			}
			if err != nil {
				err = publishWithoutLink(r, source, dest)
			}
			if errors.Is(err, os.ErrExist) {
				continue
			}
			if err != nil {
				return r.localRecord(m), err
			}
		} else if err != nil {
			err = publishWithoutLink(r, source, dest)
			if errors.Is(err, os.ErrExist) {
				continue
			}
			if err != nil {
				return r.localRecord(m), err
			}
		}
		if err := syncDirectory(m.opts.DownloadsDir); err != nil {
			return r.localRecord(m), err
		}
		return m.finishDecision(r, true)
	}
	return r.localRecord(m), errors.New("could not find a free download filename")
}

func publishWithoutLink(r storedReceipt, source, dest string) error {
	if r.Witness == "" {
		return errors.New("destination does not identify files reliably for atomic saving")
	}
	return renameExclusive(source, dest)
}

func verifiedCopy(source, dest string, size int64, digest string) error {
	in, err := privateFile(source, size)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, size+1))
	if err == nil && (n != size || hex.EncodeToString(h.Sum(nil)) != digest) {
		err = errors.New("staged file changed while copying")
	}
	return errors.Join(err, out.Sync(), out.Close())
}

// reconcileSave resolves a crash between publication and the durable decision.
// Only the exact inode that we prepared can prove a previous save. A colliding
// filename, even with identical contents, never proves that we published it.
func (m *Manager) reconcileSave(r storedReceipt) (storedReceipt, error) {
	dest := r.destination(m.opts.DownloadsDir)
	witness := filepath.Join(m.receiptDir(), r.Stage)
	if r.Scratch != "" {
		witness = filepath.Join(m.opts.DownloadsDir, r.Scratch)
	}
	published := sameRegularFile(witness, dest)
	if !published && r.Scratch != "" && r.Witness != "" {
		_, werr := os.Lstat(witness)
		info, derr := os.Lstat(dest)
		if errors.Is(werr, os.ErrNotExist) && derr == nil && info.Mode().IsRegular() &&
			fileIdentity(info) == r.Witness && info.Size() == r.Size {
			digest, err := hashFileSHA256(dest)
			published = err == nil && digest == r.Digest
		}
	}
	if published {
		if err := syncDirectory(m.opts.DownloadsDir); err != nil {
			return r, err
		}
		_, err := m.finishDecision(r, true)
		return m.recovered[r.ID], err
	}
	// Nothing was published. Leave the verified original for an explicit retry.
	if r.Scratch != "" {
		if err := removeIfPresent(witness); err != nil {
			return r, err
		}
	}
	r.State, r.Scratch, r.Witness, r.Collision = "pending", "", "", 0
	if err := m.saveIntent(r); err != nil {
		return r, err
	}
	return r, nil
}

func (m *Manager) finishDecision(r storedReceipt, saved bool) (model.TransferRecord, error) {
	sender := r.SenderName
	r.State = "rejected"
	if saved {
		r.State = "saved"
	}
	r.Decided = model.NowRFC3339()
	r.Fingerprint, r.Witness, r.SenderName = "", "", ""
	if err := m.saveIntent(r); err != nil {
		return model.TransferRecord{}, err
	}
	rec := r.localRecord(m)
	if saved {
		rec.SavedPath = r.destination(m.opts.DownloadsDir)
	}
	m.putRecord(rec)
	m.cleanDecision(r)
	if saved {
		m.publish("transfer.completed", rec)
		if m.opts.Notifier != nil {
			m.opts.Notifier.Notify("GazeDrop XR", fmt.Sprintf("Beamed from %s", sender),
				fmt.Sprintf("%s (%s) saved to GazeDrop", filepath.Base(rec.SavedPath), humanBytes(rec.TotalBytes)))
		}
	} else {
		m.publish("transfer.failed", rec)
	}
	return rec, nil
}

// Commit the decision before cleanup. If the process exits between these two
// writes, Restore can safely retry the private-file removals without publishing.
func (m *Manager) cleanDecision(r storedReceipt) storedReceipt {
	if r.Stage == "" && r.Scratch == "" {
		return r
	}
	if r.Stage != "" && removeIfPresent(filepath.Join(m.receiptDir(), r.Stage)) != nil {
		return r
	}
	if r.Scratch != "" && removeIfPresent(filepath.Join(m.opts.DownloadsDir, r.Scratch)) != nil {
		return r
	}
	clean := r
	clean.Stage, clean.Scratch = "", ""
	if m.saveIntent(clean) != nil {
		return r
	}
	return clean
}
