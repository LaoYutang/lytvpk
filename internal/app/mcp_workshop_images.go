package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"vpk-manager/internal/network"
)

const (
	workshopMCPImageLinkPageSize   = 12
	workshopMCPImageThumbnailLimit = 3
	workshopMCPGalleryLimit        = 120
)

type workshopMCPImagesInput struct {
	workshopMCPItemInput
	Delivery string   `json:"delivery,omitempty" jsonschema:"links（默认）返回图片链接，thumbnails 返回有界图片。"`
	ImageIDs []string `json:"image_ids,omitempty" jsonschema:"thumbnails 可选要查看的图库 image_id，最多 3 个；省略时取开头几张。"`
	Size     string   `json:"size,omitempty" jsonschema:"thumbnails 的尺寸：small（默认 256 像素）或 large（960 像素）。"`
	Cursor   string   `json:"cursor,omitempty" jsonschema:"links 返回的续页游标。使用时省略其余参数。"`
}

type workshopMCPImage struct {
	ImageID      string `json:"image_id"`
	Role         string `json:"role"`
	SourceURL    string `json:"source_url"`
	Position     int    `json:"position"`
	Status       string `json:"status"`
	ContentIndex *int   `json:"content_index,omitempty"`
	Note         string `json:"note,omitempty"`
}

type workshopMCPImagesOutput struct {
	workshopMCPItemLinks
	GalleryStatus string             `json:"gallery_status"`
	Images        []workshopMCPImage `json:"images"`
	NextCursor    string             `json:"next_cursor,omitempty"`
}

type workshopMCPGalleryImage struct {
	source string
	role   string
}

type workshopMCPGallery struct {
	id     string
	status string
	images []workshopMCPGalleryImage
}

type workshopMCPImagePage struct {
	galleryKey string
	offset     int
}

func (h *workshopMCPTools) getImages(ctx context.Context, _ *mcp.CallToolRequest, input workshopMCPImagesInput) (*mcp.CallToolResult, workshopMCPImagesOutput, error) {
	return h.imagesWithOperation(ctx, h.operation(ctx), input)
}

func (h *workshopMCPTools) imagesWithOperation(ctx context.Context, op apiOperation, input workshopMCPImagesInput) (*mcp.CallToolResult, workshopMCPImagesOutput, error) {
	client, line := mcpWorkshopClientKey(ctx), op.cachePrefix()
	thumbnail := input.Delivery == "thumbnails"
	edge := 256
	if input.Size == "large" {
		edge = 960
	}
	if input.Delivery != "" && input.Delivery != "links" && !thumbnail {
		return nil, workshopMCPImagesOutput{}, fmt.Errorf("INVALID_ARGUMENT: delivery 应为 links 或 thumbnails")
	}
	if (!thumbnail && (len(input.ImageIDs) != 0 || input.Size != "")) ||
		(input.Size != "" && input.Size != "small" && input.Size != "large") ||
		len(input.ImageIDs) > workshopMCPImageThumbnailLimit {
		return nil, workshopMCPImagesOutput{}, fmt.Errorf("INVALID_ARGUMENT: image_ids 和 size 仅支持 thumbnails，最多选择三张图")
	}
	var id string
	var page workshopMCPImagePage
	var gallery workshopMCPGallery
	if input.Cursor != "" {
		if input.WorkshopID != "" || input.WorkshopURL != "" || input.Delivery != "" {
			return nil, workshopMCPImagesOutput{}, fmt.Errorf("INVALID_ARGUMENT: 使用 cursor 时请省略其余参数")
		}
		var ok bool
		page, ok = h.imagePages.get(input.Cursor, client, line)
		if ok {
			gallery, ok = h.images.get(page.galleryKey, client, line)
		}
		if !ok {
			return nil, workshopMCPImagesOutput{}, fmt.Errorf("CURSOR_EXPIRED: 请重新读取图片列表")
		}
		id = gallery.id
	} else {
		var err error
		id, err = input.canonicalID()
		if err != nil {
			return nil, workshopMCPImagesOutput{}, err
		}
	}
	positions := make([]int, 0, workshopMCPImageLinkPageSize)
	if len(input.ImageIDs) > 0 {
		var err error
		page.galleryKey, gallery, positions, err = h.selectWorkshopMCPImages(input.ImageIDs, id, client, line)
		if err != nil {
			return nil, workshopMCPImagesOutput{}, err
		}
	} else {
		if page.galleryKey == "" {
			var err error
			gallery, err = h.loadWorkshopMCPGallery(op, id)
			if err != nil {
				return nil, workshopMCPImagesOutput{}, err
			}
			page.galleryKey = h.images.add(client, line, gallery)
		}
		limit := workshopMCPImageLinkPageSize
		if thumbnail {
			limit = workshopMCPImageThumbnailLimit
		}
		for index := page.offset; index < min(page.offset+limit, len(gallery.images)); index++ {
			positions = append(positions, index)
		}
	}
	out := workshopMCPImagesOutput{
		workshopMCPItemLinks: workshopMCPLinks(id), GalleryStatus: gallery.status,
		Images: make([]workshopMCPImage, 0, len(positions)),
	}
	var content []mcp.Content
	for _, position := range positions {
		if err := ctx.Err(); err != nil {
			return nil, workshopMCPImagesOutput{}, workshopMCPError(err, true)
		}
		entry := gallery.images[position]
		image := workshopMCPImage{
			ImageID: page.galleryKey + "." + strconv.Itoa(position+1), Role: entry.role,
			SourceURL: entry.source, Position: position + 1, Status: "link",
		}
		if thumbnail {
			image.Status = "link_only"
			image.Note = "预览暂不可用，可使用来源链接。"
			if h.app.proxyServer != nil {
				data, mime, err := h.app.proxyServer.FetchWorkshopMCPImage(ctx, entry.source, h.app.GetWorkshopPreferredIP(), edge)
				if err == nil {
					index := len(content) + 1 // Content[0] is the metadata text.
					image.Status, image.Note, image.ContentIndex = "thumbnail", "", &index
					content = append(content, &mcp.ImageContent{Data: data, MIMEType: mime})
				}
			}
		}
		out.Images = append(out.Images, image)
	}
	if err := ctx.Err(); err != nil {
		return nil, workshopMCPImagesOutput{}, workshopMCPError(err, true)
	}
	if !thumbnail && page.offset+len(positions) < len(gallery.images) {
		page.offset += len(positions)
		out.NextCursor = h.imagePages.add(client, line, page)
	}
	if len(content) == 0 {
		return nil, out, nil
	}
	metadata, err := json.Marshal(out)
	if err != nil {
		return nil, workshopMCPImagesOutput{}, err
	}
	return &mcp.CallToolResult{
		Content: append([]mcp.Content{&mcp.TextContent{Text: string(metadata)}}, content...),
	}, out, nil
}

func (h *workshopMCPTools) selectWorkshopMCPImages(ids []string, id, client, line string) (string, workshopMCPGallery, []int, error) {
	var key string
	var gallery workshopMCPGallery
	seen := make(map[int]bool, len(ids))
	positions := make([]int, 0, len(ids))
	for _, imageID := range ids {
		imageKey, number, ok := strings.Cut(imageID, ".")
		position, parseErr := strconv.Atoi(number)
		if !ok || parseErr != nil || position < 1 || (key != "" && imageKey != key) {
			return "", workshopMCPGallery{}, nil, fmt.Errorf("INVALID_ARGUMENT: image_ids 应来自同一个工坊图库结果")
		}
		if key == "" {
			var found bool
			gallery, found = h.images.get(imageKey, client, line)
			if !found || gallery.id != id {
				return "", workshopMCPGallery{}, nil, fmt.Errorf("IMAGE_REF_EXPIRED: 请重新读取该工坊物品的图片列表")
			}
			key = imageKey
		}
		if position > len(gallery.images) {
			return "", workshopMCPGallery{}, nil, fmt.Errorf("INVALID_ARGUMENT: image_id 超出了图库范围")
		}
		if !seen[position] {
			positions = append(positions, position-1)
			seen[position] = true
		}
	}
	return key, gallery, positions, nil
}

func (h *workshopMCPTools) loadWorkshopMCPGallery(op apiOperation, id string) (workshopMCPGallery, error) {
	base, err := h.publicItem(op, id, false)
	if err != nil {
		return workshopMCPGallery{}, err
	}
	gallery := workshopMCPGallery{id: id, status: "unknown", images: []workshopMCPGalleryImage{}}
	seen := make(map[string]bool)
	add := func(source, role string) bool {
		canonical, ok := network.WorkshopMCPImageSource(source)
		if !ok || seen[canonical] || len(gallery.images) >= workshopMCPGalleryLimit {
			return false
		}
		seen[canonical] = true
		gallery.images = append(gallery.images, workshopMCPGalleryImage{canonical, role})
		return true
	}
	add(base.PreviewUrl, "cover")
	expanded, err := h.publicItem(op, id, true)
	if err != nil {
		if errors.Is(op.ctx.Err(), context.Canceled) || errors.Is(op.ctx.Err(), context.DeadlineExceeded) ||
			strings.HasPrefix(err.Error(), "ITEM_UNAVAILABLE:") || len(gallery.images) == 0 {
			return workshopMCPGallery{}, err
		}
		gallery.status = "partial"
		return gallery, nil
	}
	for _, preview := range expanded.Previews {
		if preview.PreviewType == 0 && add(preview.PreviewUrl, "preview") {
			gallery.status = "available"
		}
	}
	if len(gallery.images) == 0 {
		gallery.status = "unavailable"
	} else if len(gallery.images) >= workshopMCPGalleryLimit {
		gallery.status = "partial"
	}
	// A cover-only result may be Steam's real gallery or the Worker fallback.
	return gallery, nil
}
