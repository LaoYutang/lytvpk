package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/panjf2000/ants/v2"

	"vpk-manager/internal/network"
)

type VPKEditWorkshop struct {
	WorkshopID  string             `json:"workshopId"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Images      []VPKEditCandidate `json:"images"`
	Warning     string             `json:"warning"`
}

type VPKEditCandidate struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

type editWorkshopQuery struct {
	id     string
	cancel context.CancelFunc
	done   chan struct{}
	result VPKEditWorkshop
	err    error
}

type editImageSource struct {
	id, url  string
	original *editOriginal
	job      *editImageJob
	failed   error
}

type editImageJob struct {
	cancel context.CancelFunc
	done   chan struct{}
	info   VPKEditImage
	err    error
}

// Only query-free original UGC images are passed to fetchCover. Steam uses
// both CDN hostnames for the same UGC path, sometimes with sizing parameters.
func editImageURL(source string) (string, string) {
	source = strings.TrimSpace(source)
	if !network.IsWorkshopImageURL(source) {
		return "", ""
	}
	u, _ := url.Parse(source)
	u.RawQuery, u.ForceQuery = "", false
	canonical, ok := network.WorkshopMCPImageSource(u.String())
	if !ok {
		return "", ""
	}
	return canonical, strings.ToLower(strings.TrimSuffix(u.Path, "/"))
}

func validEditWorkshop(item steamWorkshopDetail, id string) bool {
	return item.PublishedFileId == id && item.FileType == 0 && len(item.ChildItems) == 0 &&
		(len(item.Result) == 0 || workshopMCPNumberIs(item.Result, 1)) &&
		(len(item.ConsumerAppID) == 0 || workshopMCPNumberIs(item.ConsumerAppID, workshopMCPAppID)) &&
		!workshopMCPBanned(item.Banned)
}

func (a *App) queryEditWorkshop(im *editImages, input string) (VPKEditWorkshop, error) {
	id, ok := workshopMCPCanonicalID(strings.TrimSpace(input))
	if !ok {
		return VPKEditWorkshop{}, errors.New("请输入有效的工坊 ID")
	}
	im.mu.Lock()
	if err := im.ctx.Err(); err != nil {
		im.mu.Unlock()
		return VPKEditWorkshop{}, err
	}
	if last := im.query; last != nil {
		if last.id == id {
			im.mu.Unlock()
			<-last.done
			return last.result, last.err
		}
		last.cancel()
	}
	if im.currentID != id {
		im.stopUnusedLocked(nil)
		im.currentID = id
	}
	ctx, cancel := context.WithCancel(im.ctx)
	query := &editWorkshopQuery{id: id, cancel: cancel, done: make(chan struct{})}
	im.query = query
	im.mu.Unlock()
	defer cancel()

	op := a.captureAPIOperation()
	op.ctx = ctx
	full, err := a.fetchWorkshopDetailSourceWithOperation(op, id, false, true)
	if err == nil && !validEditWorkshop(full, id) {
		err = errors.New("未找到对应的求生之路 2 工坊物品")
	}
	var cover, warning string
	if err == nil && ctx.Err() == nil {
		// The expanded preview_url may be a screenshot. Only legacy servers
		// omit cover_url. An explicit empty value means there is no cover.
		if full.CoverURL == nil {
			base, baseErr := a.fetchWorkshopDetailSourceWithOperation(op, id, false, false)
			if baseErr != nil || !validEditWorkshop(base, id) {
				warning = "未能获取工坊原封面，请稍后重试"
			} else {
				cover = base.PreviewUrl
			}
		} else if json.Unmarshal(full.CoverURL, &cover) != nil {
			warning = "工坊原封面地址格式无效"
		}
	}

	im.mu.Lock()
	defer im.mu.Unlock()
	if im.query == query {
		im.query = nil
	}
	if ctx.Err() != nil {
		err = context.Canceled
	} else if err == nil {
		query.result = VPKEditWorkshop{
			WorkshopID: id, Title: full.Title, Description: full.Description,
			Images: im.galleryLocked(cover, full.Previews), Warning: warning,
		}
	}
	query.err = err
	close(query.done)
	return query.result, query.err
}

func (im *editImages) galleryLocked(cover string, previews []WorkshopPreviewImage) []VPKEditCandidate {
	images := make([]VPKEditCandidate, 0, len(previews)+1)
	active := make(map[string]*editImageSource)
	seen := make(map[*editOriginal]bool)
	add := func(raw, role string) {
		source, key := editImageURL(raw)
		if key == "" {
			return
		}
		item := im.sources[key]
		if item == nil {
			item = &editImageSource{id: rand.Text(), url: source}
			im.sources[key] = item
		}
		if active[item.id] != nil || seen[item.original] {
			return
		}
		if item.original != nil {
			seen[item.original] = true
		}
		active[item.id] = item
		images = append(images, VPKEditCandidate{ID: item.id, Role: role})
	}
	add(cover, "cover")
	for _, preview := range previews {
		if preview.PreviewType == 0 {
			add(preview.PreviewUrl, "preview")
		}
	}
	im.stopUnusedLocked(active)
	return images
}

func (im *editImages) stopUnusedLocked(next map[string]*editImageSource) {
	for id, old := range im.active {
		if next[id] == nil && old.job != nil {
			old.job.cancel()
			old.job = nil
		}
	}
	im.active = next
}

func (a *App) loadEditImage(im *editImages, id string, retry bool) (VPKEditImage, error) {
	im.mu.Lock()
	src := im.active[id]
	if src == nil || im.ctx.Err() != nil {
		im.mu.Unlock()
		return VPKEditImage{}, errors.New("图片已失效，请重新获取工坊信息")
	}
	if src.original != nil {
		info := src.original.info
		im.mu.Unlock()
		return info, nil
	}
	if job := src.job; job != nil {
		im.mu.Unlock()
		<-job.done
		return job.info, job.err
	}
	if src.failed != nil && !retry {
		err := src.failed
		im.mu.Unlock()
		return VPKEditImage{}, err
	}
	if im.dir == "" {
		dir, err := os.MkdirTemp("", "LytVPK-edit-*")
		if err != nil {
			im.mu.Unlock()
			return VPKEditImage{}, errors.New("无法创建图片临时目录")
		}
		im.dir = dir
	}
	ctx, cancel := context.WithCancel(im.ctx)
	defer cancel()
	job := &editImageJob{done: make(chan struct{}), cancel: cancel}
	src.job = job
	im.mu.Unlock()

	original, err := a.downloadEditImage(ctx, im, src.url)
	im.mu.Lock()
	defer im.mu.Unlock()
	if src.job != job || ctx.Err() != nil {
		err = context.Canceled
	} else {
		src.job = nil
		src.failed = err
		if err == nil {
			// Resolve byte-identical aliases to the same selection ID. The
			// caller orders by gallery position, never by completion time.
			cached := im.content[original.hash]
			if cached == nil {
				cached = original
				im.content[cached.hash] = cached
				original = nil
			}
			src.original = cached
			job.info = cached.info
		}
	}
	if original != nil {
		_ = os.Remove(original.path)
	}
	job.err = err
	close(job.done)
	return job.info, job.err
}

// Bound admission before submitting to the existing cover pool. The bridge
// waits only for this image. Closing the editor cancels queued callers too.
func (a *App) downloadEditImage(ctx context.Context, im *editImages, source string) (*editOriginal, error) {
	select {
	case im.slots <- struct{}{}:
		defer func() { <-im.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// A canceled worker may have freed this slot while the rest of the old
	// gallery was still being invalidated. Wait for that transition to finish.
	im.mu.Lock()
	err := ctx.Err()
	im.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var original *editOriginal
	var loadErr error
	done := make(chan struct{})
	if err := ants.Submit(func() {
		defer close(done)
		client, err := a.newCoverClient(a.GetWorkshopProxyConfig())
		if err != nil {
			loadErr = err
			return
		}
		if a.coverTransport != nil {
			client.Transport = a.coverTransport
		}
		defer client.CloseIdleConnections()
		path, err := client.fetchCover(ctx, source, im.dir, nil)
		if err != nil {
			loadErr = err
			return
		}
		original, loadErr = readEditOriginal(ctx, path, false)
		if loadErr != nil {
			_ = os.Remove(path)
			original = nil
		}
	}); err != nil {
		return nil, errors.New("无法启动工坊图片下载")
	}
	<-done
	return original, loadErr
}
