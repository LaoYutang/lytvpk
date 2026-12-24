package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vpk-manager/internal/platform/protocol"
)

// Only opaque handles are accepted after opening a scanned file. No bridge
// call can choose the destination of either sidecar.
type VPKEditDraft struct {
	SessionID         string `json:"sessionId"`
	HasMeta           bool   `json:"hasMeta"`
	WorkshopID        string `json:"workshopId"`
	IDSource          string `json:"idSource"`
	Title             string `json:"title"`
	Description       string `json:"description"`
	ImageName         string `json:"imageName"`
	TrackingStartedAt string `json:"trackingStartedAt"`
}

type vpkEditSession struct {
	root, path string
	initial    editSidecars
	images     *editImages
	cancel     context.CancelFunc
	users      sync.WaitGroup
}

type vpkEditSessions struct {
	mu           sync.Mutex
	active       map[string]*vpkEditSession
	shuttingDown bool
	owners       sync.WaitGroup
}

var errEditExpired = errors.New("编辑会话已结束，请重新打开文件详情")
var errEditStale = errors.New("MOD 或附属文件已变化，请刷新后重新编辑")

func (a *App) BeginVPKEdit(path string) (VPKEditDraft, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	var draft VPKEditDraft
	cached, ok := a.vpkCache.Load(path)
	if !ok || !coverVPKInRoot(a.rootDir, path) {
		return draft, errEditStale
	}
	workshopMetaMu.RLock()
	snapshot, err := captureEditSidecars(path)
	workshopMetaMu.RUnlock()
	if err != nil {
		return draft, fmt.Errorf("读取 MOD 编辑信息失败：%w", err)
	}
	cache := cached.(*VPKFileCache)
	if snapshot.vpk.Modified != cache.ModTime.UnixNano() || snapshot.vpk.Size != cache.Size {
		return draft, errEditStale
	}
	meta, err := decodeEditMeta(snapshot.Meta)
	if err != nil {
		return draft, err
	}
	draft.HasMeta = snapshot.Meta != nil
	draft.Title, draft.Description = meta.Title, meta.Description
	draft.TrackingStartedAt = meta.TrackingStartedAt
	if protocol.IsValidWorkshopID(meta.WorkshopID) {
		draft.WorkshopID, draft.IDSource = meta.WorkshopID, "meta"
	} else if !strings.HasPrefix(meta.WorkshopID, "direct-") && (meta.Manual == nil || !meta.Manual.Unbound) {
		if id, err := protocol.ParseWorkshopID(cache.File.AddonURL0); err == nil && protocol.IsValidWorkshopID(id) {
			draft.WorkshopID, draft.IDSource = id, "vpk"
		} else if id := resolveLocalWorkshopID(a.rootDir, path, "", ""); id != "" {
			draft.WorkshopID, draft.IDSource = id, "filename"
		}
	}
	if snapshot.ImageExt != "" {
		draft.ImageName = filepath.Base(sidecarPath(path, snapshot.ImageExt))
	}
	edits := &a.vpkEdits
	edits.mu.Lock()
	defer edits.mu.Unlock()
	if edits.shuttingDown {
		return VPKEditDraft{}, errEditExpired
	}
	if edits.active == nil {
		edits.active = make(map[string]*vpkEditSession)
	}
	ctx, cancel := context.WithCancel(context.Background())
	draft.SessionID = rand.Text()
	edits.active[draft.SessionID] = &vpkEditSession{root: a.rootDir, path: path, initial: snapshot, images: newEditImages(ctx), cancel: cancel}
	edits.owners.Add(1)
	return draft, nil
}

// Removing the session stops admission before waiting for existing users.
// An in-flight save owns its session exclusively and drains downloads on exit.
func (r *vpkEditSessions) get(id string, take bool) (*vpkEditSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.active[id]
	if s == nil {
		return nil, errEditExpired
	}
	if take {
		delete(r.active, id)
	} else {
		s.users.Add(1)
	}
	return s, nil
}

func (r *vpkEditSessions) release(s *vpkEditSession) {
	defer r.owners.Done()
	s.cancel()
	s.users.Wait()
	s.images.close()
}

func (a *App) CloseVPKEdit(sessionID string) {
	if s, err := a.vpkEdits.get(sessionID, true); err == nil {
		a.vpkEdits.release(s)
	}
}

func (r *vpkEditSessions) shutdown() {
	r.mu.Lock()
	r.shuttingDown = true
	sessions := r.active
	r.active = nil
	for _, s := range sessions {
		s.cancel()
	}
	r.mu.Unlock()
	for _, s := range sessions {
		r.release(s)
	}
	r.owners.Wait()
}

func (a *App) QueryVPKEditWorkshop(sessionID, workshopID string) (VPKEditWorkshop, error) {
	s, err := a.vpkEdits.get(sessionID, false)
	if err != nil {
		return VPKEditWorkshop{}, err
	}
	defer s.users.Done()
	if !protocol.IsValidWorkshopID(strings.TrimSpace(workshopID)) {
		return VPKEditWorkshop{}, errors.New("请输入有效的工坊 ID")
	}
	return a.queryEditWorkshop(s.images, workshopID)
}

func (a *App) LoadVPKEditImage(sessionID, id string, retry bool) (VPKEditImage, error) {
	s, err := a.vpkEdits.get(sessionID, false)
	if err != nil {
		return VPKEditImage{}, err
	}
	defer s.users.Done()
	return a.loadEditImage(s.images, id, retry)
}

func (a *App) ChooseVPKEditImage(sessionID string) (VPKEditImage, error) {
	s, err := a.vpkEdits.get(sessionID, false)
	if err != nil {
		return VPKEditImage{}, err
	}
	defer s.users.Done()
	return a.chooseEditImage(s.images)
}

func (a *App) SaveVPKEdit(sessionID string, patch map[string]string, imageID string) error {
	s, err := a.vpkEdits.get(sessionID, true)
	if err != nil {
		return err
	}
	defer a.vpkEdits.release(s)
	var ext string
	var data []byte
	if imageID != "" {
		ext, data, err = s.images.output(imageID)
		if err != nil {
			return err
		}
	}
	s.cancel()
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rootDir != s.root || !coverVPKInRoot(s.root, s.path) {
		return errEditStale
	}
	if _, ok := a.vpkCache.Load(s.path); !ok {
		return errEditStale
	}
	if err := s.commit(patch, ext, data); err != nil {
		return err
	}
	// Force a fresh parse even on filesystems with coarse modification times.
	a.vpkCache.Delete(s.path)
	a.processVPKFileWithCache(s.path)
	return nil
}

func (s *vpkEditSession) commit(patch map[string]string, ext string, data []byte) error {
	workshopMetaMu.Lock()
	defer workshopMetaMu.Unlock()
	current, err := captureEditSidecars(s.path)
	if err != nil {
		return err
	}
	if !current.sameVPK(s.initial) || !current.sameImages(s.initial) {
		return errEditStale
	}
	meta, err := mergeEditMeta(s.initial.Meta, current.Meta, patch, time.Now().UTC())
	if err != nil {
		return err
	}
	if meta == nil && ext == "" {
		return nil
	}
	return commitEditSidecars(s.path, current, meta, ext, data)
}

// The caller holds vpkScanMu. Only revisit directories where the scan saw
// a journal. A junction must never redirect recovery outside the scan tree.
func (a *App) recoverPendingEdits(dirs map[string]bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	workshopMetaMu.Lock()
	defer workshopMetaMu.Unlock()
	base, err := filepath.EvalSymlinks(a.rootDir)
	if err != nil {
		return err
	}
	for dir := range dirs {
		rel, err := filepath.Rel(a.rootDir, dir)
		if err != nil || !filepath.IsLocal(rel) {
			return errEditStale
		}
		actual, err := filepath.EvalSymlinks(dir)
		if err != nil || !sameDownloadTaskPath(actual, filepath.Join(base, rel)) {
			return errEditStale
		}
		if err := recoverEditTransactions(dir); err != nil {
			return err
		}
	}
	return nil
}
