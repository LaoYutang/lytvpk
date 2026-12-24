package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A VPK itself is never moved or rewritten. A changed file identity or a
// same-length edit to a sidecar must invalidate an open draft.
type editFileStamp struct {
	Size     int64
	Modified int64
	ID       string
	Digest   string
	info     os.FileInfo
}

func (s editFileStamp) matches(other editFileStamp) bool {
	return s.Size == other.Size && s.Modified == other.Modified && s.ID == other.ID &&
		s.Digest == other.Digest && (s.info == nil || other.info == nil || os.SameFile(s.info, other.info))
}

type editSidecars struct {
	Meta     []byte
	ImageExt string
	vpk      editFileStamp
	meta     editFileStamp
	images   map[string]editFileStamp
}

func (s editSidecars) sameImages(other editSidecars) bool {
	if len(s.images) != len(other.images) {
		return false
	}
	for ext, stamp := range s.images {
		if !stamp.matches(other.images[ext]) {
			return false
		}
	}
	return true
}

func (s editSidecars) sameVPK(other editSidecars) bool {
	return s.vpk.matches(other.vpk)
}

// Absence is represented by a zero stamp. Do not accept links, devices,
// directories, or a different file opened between the two checks.
func readEditFile(root *os.Root, name string, content *[]byte) (editFileStamp, error) {
	var empty editFileStamp
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	if !info.Mode().IsRegular() {
		return empty, fmt.Errorf("无法编辑非常规文件 %s", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return empty, fmt.Errorf("文件已变化 %s", name)
	}
	stamp := editFileStamp{Size: actual.Size(), Modified: actual.ModTime().UnixNano(), ID: coverFileID(f), info: actual}
	if strings.EqualFold(filepath.Ext(name), ".vpk") {
		return stamp, nil
	}
	if content != nil {
		if actual.Size() > coverMaxBytes {
			return empty, fmt.Errorf("文件过大，无法编辑 %s", name)
		}
		data, err := io.ReadAll(io.LimitReader(f, actual.Size()+1))
		if err != nil {
			return empty, err
		}
		if int64(len(data)) != actual.Size() {
			return empty, fmt.Errorf("文件大小已变化 %s", name)
		}
		*content = data
		stamp.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
	} else {
		hash := sha256.New()
		if _, err := io.Copy(hash, f); err != nil {
			return empty, err
		}
		stamp.Digest = fmt.Sprintf("%x", hash.Sum(nil))
	}
	return stamp, nil
}

func validEditVPK(name string) bool {
	return validMCPModFilename(name) && strings.EqualFold(filepath.Ext(name), ".vpk") && len(name) > len(".vpk")
}

func captureEditSidecars(vpk string) (editSidecars, error) {
	root, err := os.OpenRoot(filepath.Dir(vpk))
	if err != nil {
		return editSidecars{}, err
	}
	defer root.Close()
	return inspectEditSidecars(root, filepath.Base(vpk))
}

func inspectEditSidecars(root *os.Root, name string) (editSidecars, error) {
	var s editSidecars
	if !validEditVPK(name) {
		return s, errors.New("无效的 VPK 文件名")
	}
	var err error
	if s.vpk, err = readEditFile(root, name, nil); err != nil {
		return s, err
	}
	if s.vpk.info == nil {
		return s, errors.New("VPK 已移走或删除")
	}
	if s.meta, err = readEditFile(root, sidecarPath(name, ".meta"), &s.Meta); err != nil {
		return s, err
	}
	s.images = make(map[string]editFileStamp)
	for _, ext := range coverExts {
		stamp, err := readEditFile(root, sidecarPath(name, ext), nil)
		if err != nil {
			return s, err
		}
		if stamp.info != nil {
			if s.ImageExt == "" {
				s.ImageExt = ext
			}
			s.images[ext] = stamp
		}
	}
	return s, nil
}

const editDirPrefix = ".lytvpk-edit-"

var editDirPattern = regexp.MustCompile(`^\.lytvpk-edit-[A-Z2-7]{26,64}$`)

func isEditTransactionDir(name string) bool {
	return strings.HasPrefix(name, editDirPrefix) && editDirPattern.MatchString(name)
}

// Only the VPK basename and supported sidecar extensions go in the journal.
// Derive all paths at use time, including during recovery after a restart.
type editChange struct {
	OldExt string
	NewExt string
	Before editFileStamp
	After  editFileStamp
}

type editTransaction struct {
	Directory string
	VPK       string
	Identity  editFileStamp
	Changes   []editChange
	root      *os.Root
}

func (t *editTransaction) path(name string) string {
	return filepath.Join(t.Directory, name)
}

func (c editChange) slot() string {
	if c.NewExt == ".meta" {
		return "meta"
	}
	return "image"
}

func writeEditFile(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// The caller serializes scans, file moves and workshop metadata updates.
// Only a fully written journal permits the first rename of a user's file.
func commitEditSidecars(vpk string, expected editSidecars, meta []byte, imageExt string, imageData []byte) error {
	if meta == nil && imageExt == "" {
		return nil
	}
	if imageExt != "" {
		if !slices.Contains(coverExts, imageExt) || len(imageData) == 0 {
			return errors.New("无效的封面文件")
		}
		if len(expected.images) > 1 {
			return errors.New("存在多张同名图片，请先保留一张后再更换封面")
		}
	}
	root, err := os.OpenRoot(filepath.Dir(vpk))
	if err != nil {
		return err
	}
	defer root.Close()
	t := editTransaction{Directory: editDirPrefix + rand.Text(), VPK: filepath.Base(vpk), Identity: expected.vpk, root: root}
	if !validEditVPK(t.VPK) {
		return errors.New("无效的 VPK 文件名")
	}
	if err := root.Mkdir(t.Directory, 0700); err != nil {
		return fmt.Errorf("无法创建编辑暂存目录：%w", err)
	}
	if err := t.prepare(expected, meta, imageExt, imageData); err != nil {
		return fmt.Errorf("无法准备编辑文件：%w", errors.Join(err, t.cleanup()))
	}
	return t.finish()
}

func (t *editTransaction) finish() error {
	if err := t.publish(); err != nil {
		if rollbackErr := t.rollback(); rollbackErr != nil {
			return fmt.Errorf("保存失败：%w。无法完整回滚，请保留 %s 并重新扫描：%w", err, filepath.Join(t.root.Name(), t.Directory), rollbackErr)
		}
		return fmt.Errorf("保存失败：%w", errors.Join(err, t.cleanup()))
	}
	if err := t.cleanup(); err != nil {
		// The durable commit point was crossed. Do not report a failed save
		// or try to undo it after some of the backups may have been removed.
		log.Printf("编辑已保存，下一次扫描将重试清理 %s：%v", t.Directory, err)
	}
	return nil
}

func (t *editTransaction) prepare(s editSidecars, meta []byte, ext string, image []byte) error {
	// A crash during staging leaves no usable journal. Bind the marker to
	// this directory before writing any data so only our own slots are swept.
	if err := writeEditFile(t.root, t.path("staging"), []byte(t.Directory)); err != nil {
		return err
	}
	if meta != nil {
		c := editChange{NewExt: ".meta", Before: s.meta}
		if s.Meta != nil {
			c.OldExt = ".meta"
		}
		t.Changes = append(t.Changes, c)
	}
	if ext != "" {
		t.Changes = append(t.Changes, editChange{OldExt: s.ImageExt, NewExt: ext, Before: s.images[s.ImageExt]})
	}
	for i, c := range t.Changes {
		if c.Before.info != nil && c.Before.info.Mode().Perm()&0200 == 0 {
			return fmt.Errorf("原文件为只读：%s", sidecarPath(t.VPK, c.OldExt))
		}
		data := image
		if c.NewExt == ".meta" {
			data = meta
		}
		name := t.path(c.slot() + ".new")
		if err := writeEditFile(t.root, name, data); err != nil {
			return err
		}
		after, err := readEditFile(t.root, name, nil)
		if err != nil {
			return err
		}
		if after.Digest != fmt.Sprintf("%x", sha256.Sum256(data)) {
			return errors.New("暂存文件已变化")
		}
		t.Changes[i].After = after
	}
	actual, err := inspectEditSidecars(t.root, t.VPK)
	if err != nil {
		return err
	}
	if !s.sameVPK(actual) || (meta != nil && !s.meta.matches(actual.meta)) || (ext != "" && !s.sameImages(actual)) {
		return errors.New("MOD 或关联文件已变化，请重新打开详情")
	}
	record, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := writeEditFile(t.root, t.path("preparing"), record); err != nil {
		return err
	}
	return commitMCPModMove(t.root, t.path("preparing"), t.path("pending"))
}

func (t *editTransaction) publish() error {
	// A different process may change either source while the journal is
	// synced or the previous sidecar is installed. Never publish a link.
	move := func(from, to string, expected editFileStamp) error {
		current, err := readEditFile(t.root, from, nil)
		if err != nil {
			return err
		}
		if current.info == nil || !expected.matches(current) || current.info.Mode().Perm()&0200 == 0 {
			return fmt.Errorf("文件已变化或为只读：%s", from)
		}
		return commitMCPModMove(t.root, from, to)
	}
	for _, c := range t.Changes {
		if c.OldExt != "" {
			if err := move(sidecarPath(t.VPK, c.OldExt), t.path(c.slot()+".old"), c.Before); err != nil {
				return err
			}
		}
		if err := move(t.path(c.slot()+".new"), sidecarPath(t.VPK, c.NewExt), c.After); err != nil {
			return err
		}
	}
	current, err := readEditFile(t.root, t.VPK, nil)
	if err != nil {
		return err
	}
	if !t.Identity.matches(current) {
		return errors.New("保存时 VPK 已移动或改变")
	}
	return commitMCPModMove(t.root, t.path("pending"), t.path("committed"))
}
