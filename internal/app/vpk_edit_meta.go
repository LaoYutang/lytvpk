package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"vpk-manager/internal/platform/protocol"
)

func decodeEditMeta(data []byte) (WorkshopMeta, error) {
	var meta WorkshopMeta
	if data == nil {
		return meta, nil
	}
	if !utf8.Valid(data) || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || json.Unmarshal(data, &meta) != nil {
		return WorkshopMeta{}, errors.New("无法读取已有 .meta，已保留原文件。请检查文件格式")
	}
	return meta, nil
}

// Patch the current JSON object instead of rebuilding it from the form. In
// particular a concurrent update check may have advanced time_updated.
func mergeEditMeta(initial, current []byte, patch map[string]string, now time.Time) ([]byte, error) {
	if len(patch) == 0 {
		return nil, nil
	}
	if (initial == nil) != (current == nil) {
		return nil, errEditStale
	}
	before, err := decodeEditMeta(initial)
	if err != nil {
		return nil, err
	}
	meta, err := decodeEditMeta(current)
	if err != nil {
		return nil, err
	}
	if before.WorkshopID != meta.WorkshopID || before.DownloadedAt != meta.DownloadedAt || before.InstalledTimeUpdated != meta.InstalledTimeUpdated || before.TrackingStartedAt != meta.TrackingStartedAt {
		return nil, errEditStale
	}
	raw := make(map[string]json.RawMessage)
	if current != nil {
		if err := json.Unmarshal(current, &raw); err != nil {
			return nil, err
		}
	}
	put := func(key, value string) { raw[key], _ = json.Marshal(value) }
	// Patch only the editor's own flags. Existing author flags (including an
	// explicit false) and extensions from other versions must survive edits.
	var flags map[string]json.RawMessage
	if data := raw["lytvpk_manual"]; data != nil {
		if err := json.Unmarshal(data, &flags); err != nil {
			return nil, err
		}
	}
	if flags == nil {
		flags = make(map[string]json.RawMessage)
	}
	mark := func(key string, enabled bool) {
		if enabled {
			flags[key] = json.RawMessage("true")
		} else {
			delete(flags, key)
		}
	}
	changed := false
	for key, value := range patch {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return nil, errors.New("输入中存在无效字符")
		}
		switch key {
		case "workshopId":
			id := strings.TrimSpace(value)
			if id != "" {
				if !protocol.IsValidWorkshopID(id) {
					return nil, errors.New("请输入有效的工坊 ID，或留空")
				}
				id = normalizeModUpdateID(id)
			}
			if id != "" && id == normalizeModUpdateID(meta.WorkshopID) {
				if _, valid := modUpdateBaseline(&meta); valid {
					continue
				}
			}
			if id != normalizeModUpdateID(meta.WorkshopID) || id == "" {
				// These fields belong only to the old binding, never the new item.
				for _, k := range []string{"file_url", "preview_url", "downloaded_at", "time_updated", "installed_time_updated", "unavailable", "tracking_started_at"} {
					delete(raw, k)
				}
			}
			put("workshop_id", id)
			mark("unbound", id == "")
			if id != "" {
				put("tracking_started_at", now.Format(time.RFC3339Nano))
			}
		case "title", "description":
			if (key == "title" && meta.Title != before.Title) || (key == "description" && meta.Description != before.Description) {
				return nil, errEditStale
			}
			mark(key, value != "")
			put(key, value)
		default:
			return nil, errors.New("包含不支持的编辑字段")
		}
		changed = true
	}
	if !changed {
		return nil, nil
	}
	raw["lytvpk_manual"], err = json.Marshal(flags)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(raw, "", "  ")
}
