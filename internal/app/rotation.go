package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// 官方标签白名单（只允许这些标签参与随机轮换）
var officialTags = map[string]bool{
	// 幸存者
	"Bill": true, "Francis": true, "Louis": true, "Zoey": true,
	"Coach": true, "Ellis": true, "Nick": true, "Rochelle": true,

	// 感染者 (虽然目前轮换逻辑只处理武器和人物，但保留这些标签作为参考)
	"tank": true, "witch": true, "hunter": true, "smoker": true,
	"boomer": true, "charger": true, "jockey": true, "spitter": true,
	"common": true, "uncommon_infected": true,

	// 武器 - 步枪
	"AK47": true, "M16": true, "sg552": true, "三连发": true, "M60": true,
	// 武器 - 冲锋枪
	"乌兹": true, "消音": true, "MP5": true,
	// 武器 - 狙击枪
	"大狙": true, "军狙": true, "猎枪": true, "鸟狙": true,
	// 武器 - 霰弹枪
	"铁喷": true, "木喷": true, "一代连喷": true, "二代连喷": true,
	// 武器 - 手枪
	"马格南": true, "小手枪": true,
	// 武器 - 其他
	"榴弹": true,

	// 近战武器
	"砍刀": true, "武士刀": true, "棒球棍": true, "匕首": true, "电锯": true,
	"撬棍": true, "消防斧": true, "平底锅": true, "吉他": true, "板球拍": true,
	"警棍": true, "高尔夫球杆": true, "铁铲": true, "草叉": true,
}

// SetModRotation 设置Mod随机轮换功能是否开启
func (a *App) SetModRotation(config RotationConfig) {
	a.mu.Lock()
	a.modRotationConfig = config
	a.mu.Unlock()

	a.saveConfig()
}

// GetModRotation 获取Mod随机轮换功能状态
func (a *App) GetModRotation() RotationConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.modRotationConfig
}

// RotateMods applies the global legacy switches and this directory's categories.
func (a *App) RotateMods() error {
	_, err := a.runRotation(rotationRequest{launch: true})
	return err
}

func (a *App) ManualRotateMods(config RotationConfig) error {
	_, err := a.runRotation(rotationRequest{legacy: config})
	return err
}

// RotateCategory runs a single category or explicitly changes the active pack.
func (a *App) RotateCategory(root string, revision int, category, mode, pack string) ([]string, error) {
	if root == "" || category == "" {
		return nil, errors.New("请先选择目录及分类")
	}
	return a.runRotation(rotationRequest{root: root, revision: revision, category: category, mode: mode, pack: pack})
}

type rotationRequest struct {
	root, category, mode, pack string
	revision                   int
	launch                     bool
	legacy                     RotationConfig
}

func (a *App) runRotation(req rotationRequest) ([]string, error) {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()
	if a.hasActiveProblemModScanSession() {
		return nil, errors.New("问题 MOD 查找期间暂停轮换")
	}
	a.mu.Lock()
	notes, err := a.runRotationLocked(req)
	a.mu.Unlock()
	if a.ctx != nil {
		if err != nil && req.launch {
			a.LogError("MOD轮换失败", err.Error(), "")
		}
		if len(notes) > 0 {
			runtime.EventsEmit(a.ctx, "rotation_log", strings.Join(notes, "\n"))
			if req.launch {
				runtime.EventsEmit(a.ctx, "show_toast", map[string]string{"type": "info", "message": notes[0]})
			}
		}
		if req.launch || req.root == "" {
			runtime.EventsEmit(a.ctx, "refresh_files", nil)
		}
	}
	return notes, err
}

func (a *App) runRotationLocked(req rotationRequest) ([]string, error) {
	l, err := a.libraryLocked()
	if err != nil {
		return nil, err
	}
	if req.root != "" && (req.root != a.rootDir || req.revision != l.Revision) {
		return nil, errors.New("目录或组合已变化，请刷新后重试")
	}
	var categories []string
	if req.launch {
		req.legacy = a.modRotationConfig
		categories = append(categories, l.Auto...)
		req.mode = l.Mode
	}
	if req.category != "" {
		categories = append(categories, req.category)
	}
	if req.legacy.EnableCharacters {
		categories = append(categories, "character")
	}
	if req.legacy.EnableWeapons {
		categories = append(categories, "weapon")
	}
	if len(categories) == 0 {
		return nil, nil
	}
	files := map[string]VPKFile{}
	manual := (req.category == "survivor" || req.category == "pack") && req.mode == "switch"
	related := map[string]bool{}
	for _, pack := range l.Packs {
		for _, m := range pack.Parts {
			if (manual && pack.ID == req.pack && m.Kind != "platform") || (!manual && pack.Type == "survivor" && m.isChoice() && slices.Contains(categories, "survivor")) {
				related[m.File] = true
			}
		}
	}
	if req.category == "survivor" && manual {
		for file := range l.Backups["survivor"] {
			related[file] = true
		}
	}
	var conflict string
	a.vpkCache.Range(func(_, v any) bool {
		f := v.(*VPKFileCache).File
		if f.Location != "root" && f.Location != "disabled" {
			return true
		}
		if !related[f.Name] && !slices.Contains(categories, l.rotationCategory(f)) {
			return true
		}
		if _, exists := files[f.Name]; exists {
			conflict = f.Name
			return false
		}
		files[f.Name] = f
		return true
	})
	if conflict != "" {
		return nil, fmt.Errorf("启用与禁用目录存在同名文件，请先处理: %s", conflict)
	}
	p := newRotationPlan(&l, files)
	p.manual = manual
	for _, cat := range categories {
		if cat == "pack" && manual {
			err = p.toggleStandalone(req.pack)
		} else if cat == "survivor" && req.mode == "switch" {
			err = p.switchPacks(req.pack, nil)
		} else {
			err = p.rotate(cat, req.mode)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := a.applyRotationLocked(p); err != nil {
		return nil, err
	}
	return p.notes, nil
}
