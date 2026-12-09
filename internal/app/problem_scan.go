package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	problemScanStatusNone         = "none"
	problemScanStatusActive       = "active"
	problemScanStatusFound        = "found"
	problemScanStatusRestored     = "restored"
	problemScanStatusFixedProblem = "fixed_problem"
	problemScanStatusInconclusive = "inconclusive"

	problemScanPhaseFixedBaseline  = "fixed_baseline"
	problemScanPhaseGroup          = "group"
	problemScanPhaseCandidateAlone = "candidate_alone"

	problemScanFindingIndividual    = "individual"
	problemScanFindingFixedConflict = "fixed_conflict"

	problemScanResultStillExists = "still_exists"
	problemScanResultGone        = "gone"
)

type ProblemModScanItem struct {
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	Size          int64    `json:"size"`
	LastModified  string   `json:"lastModified"`
	Title         string   `json:"title"`
	PrimaryTag    string   `json:"primaryTag"`
	SecondaryTags []string `json:"secondaryTags"`
	WorkshopID    string   `json:"workshopId"`
}

type ProblemModScanSession struct {
	Active            bool                 `json:"active"`
	Status            string               `json:"status"`
	RootDir           string               `json:"rootDir"`
	Round             int                  `json:"round"`
	OriginalEnabled   []ProblemModScanItem `json:"originalEnabled"`
	FixedMods         []ProblemModScanItem `json:"fixedMods,omitempty"`
	Phase             string               `json:"phase,omitempty"`
	Finding           string               `json:"finding,omitempty"`
	CurrentCandidates []ProblemModScanItem `json:"currentCandidates"`
	CurrentDisabled   []ProblemModScanItem `json:"currentDisabled"`
	CurrentEnabled    []ProblemModScanItem `json:"currentEnabled"`
	AppliedDisabled   []ProblemModScanItem `json:"appliedDisabled"`
	SuspiciousMod     *ProblemModScanItem  `json:"suspiciousMod,omitempty"`
	StartedAt         string               `json:"startedAt"`
	UpdatedAt         string               `json:"updatedAt"`
	Message           string               `json:"message,omitempty"`
}

func (a *App) GetProblemModScanSession() ProblemModScanSession {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()

	session, err := a.loadProblemModScanSession()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return ProblemModScanSession{
				Active:  false,
				Status:  problemScanStatusNone,
				Message: err.Error(),
			}
		}
		return emptyProblemModScanSession()
	}
	return session
}

func (a *App) StartProblemModScan() (ProblemModScanSession, error) {
	return a.StartProblemModScanWithFixed(nil)
}

func (a *App) StartProblemModScanWithFixed(fixedNames []string) (ProblemModScanSession, error) {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()

	if active, err := a.loadProblemModScanSession(); err == nil && active.Active {
		return active, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return emptyProblemModScanSession(), fmt.Errorf("读取上次查找状态失败: %w", err)
	}

	if strings.TrimSpace(a.rootDir) == "" {
		return emptyProblemModScanSession(), fmt.Errorf("请先选择 addons 目录")
	}
	original := make([]ProblemModScanItem, 0)
	for _, file := range a.GetVPKFiles() {
		if file.Enabled && file.Location == "root" {
			original = append(original, problemScanItemFromVPK(file))
		}
	}
	sortProblemScanItems(original)
	if len(original) == 0 {
		return emptyProblemModScanSession(), fmt.Errorf("当前没有可参与查找的已启用根目录 Mod")
	}
	if err := a.validateProblemScanItems(original); err != nil {
		return emptyProblemModScanSession(), err
	}

	fixed, err := selectFixedProblemScanItems(original, fixedNames)
	if err != nil {
		return emptyProblemModScanSession(), err
	}

	now := time.Now().Format(time.RFC3339)
	session := ProblemModScanSession{
		Active:            true,
		Status:            problemScanStatusActive,
		RootDir:           a.rootDir,
		Round:             1,
		OriginalEnabled:   cloneProblemScanItems(original),
		FixedMods:         fixed,
		CurrentCandidates: problemScanItemsExcept(original, fixed),
		StartedAt:         now,
		UpdatedAt:         now,
	}
	if len(fixed) > 0 {
		if err := a.verifyProblemScanRootCount(len(original)); err != nil {
			return emptyProblemModScanSession(), err
		}
		session.Phase = problemScanPhaseFixedBaseline
		session.CurrentDisabled = cloneProblemScanItems(session.CurrentCandidates)
		session.CurrentEnabled = cloneProblemScanItems(fixed)
	} else {
		if len(original) == 1 {
			session.Active = false
			session.Status = problemScanStatusFound
			session.SuspiciousMod = &session.CurrentCandidates[0]
			session.Message = "当前只有一个可疑 Mod"
			return session, nil
		}
		session.CurrentDisabled, session.CurrentEnabled = splitProblemScanCandidates(session.CurrentCandidates)
	}
	session.AppliedDisabled = problemScanItemsExcept(session.OriginalEnabled, session.CurrentEnabled)

	// 保存原始列表后再移动文件，确保应用意外退出后仍可恢复。
	if err := a.saveProblemModScanSession(session); err != nil {
		return emptyProblemModScanSession(), err
	}
	err = a.applyProblemScanRound(&session)
	if err == nil {
		err = a.saveProblemModScanSession(session)
	}
	if err != nil {
		if restoreErr := a.restoreProblemScanOriginalState(&session); restoreErr != nil {
			return session, errors.Join(err, fmt.Errorf("恢复原始启用状态失败: %w", restoreErr))
		}
		return emptyProblemModScanSession(), errors.Join(err, a.deleteProblemModScanSession())
	}
	return session, nil
}

func selectFixedProblemScanItems(items []ProblemModScanItem, names []string) ([]ProblemModScanItem, error) {
	if len(names) == 0 {
		return nil, nil
	}
	eligible := make(map[string]ProblemModScanItem, len(items))
	for _, item := range items {
		eligible[problemScanItemKey(item)] = item
	}

	fixed := make([]ProblemModScanItem, 0, len(names))
	for _, name := range names {
		key := strings.ToLower(name)
		item, ok := eligible[key]
		if !ok {
			return nil, fmt.Errorf("固定 Mod 已不在当前启用列表中，请刷新后重新选择: %s", name)
		}
		fixed = append(fixed, item)
	}

	sortProblemScanItems(fixed)
	return slices.CompactFunc(fixed, func(a, b ProblemModScanItem) bool {
		return problemScanItemKey(a) == problemScanItemKey(b)
	}), nil
}

func (a *App) SubmitProblemModScanResult(result string) (ProblemModScanSession, error) {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()

	previous, err := a.loadProblemModScanSession()
	if err != nil {
		return emptyProblemModScanSession(), fmt.Errorf("没有正在进行的问题 Mod 查找")
	}
	if !previous.Active {
		return previous, fmt.Errorf("问题 Mod 查找未处于进行中")
	}
	if result != problemScanResultStillExists && result != problemScanResultGone {
		return previous, fmt.Errorf("未知的查找结果: %s", result)
	}
	if err := a.ensureProblemScanRoot(&previous); err != nil {
		return previous, err
	}
	if err := a.verifyProblemScanRoundApplied(&previous); err != nil {
		return previous, fmt.Errorf("本轮 Mod 状态已变化，请退出查找模式恢复原有设置: %w", err)
	}

	next := previous
	if next.Phase == "" {
		if err := advanceLegacyProblemScan(&next, result); err != nil {
			return previous, err
		}
	} else if err := advanceFixedProblemScan(&next, result == problemScanResultStillExists); err != nil {
		return previous, err
	}
	next.UpdatedAt = time.Now().Format(time.RFC3339)

	if !next.Active {
		if err := a.finishProblemScan(&next); err != nil {
			return previous, a.recoverProblemScanRound(&previous, err)
		}
		return next, nil
	}

	next.AppliedDisabled = problemScanItemsExcept(next.OriginalEnabled, next.CurrentEnabled)
	if err := a.applyProblemScanRound(&next); err != nil {
		return previous, a.recoverProblemScanRound(&previous, err)
	}
	if err := a.saveProblemModScanSession(next); err != nil {
		return previous, a.recoverProblemScanRound(&previous, err)
	}
	return next, nil
}

func advanceLegacyProblemScan(session *ProblemModScanSession, result string) error {
	next := session.CurrentEnabled
	if result == problemScanResultGone {
		next = session.CurrentDisabled
	}
	if len(next) == 0 {
		return fmt.Errorf("当前反馈无法继续缩小范围，请退出查找后重新开始")
	}

	session.CurrentCandidates = cloneProblemScanItems(next)
	sortProblemScanItems(session.CurrentCandidates)
	session.Round++
	if len(next) == 1 {
		session.Active = false
		session.Status = problemScanStatusFound
		session.SuspiciousMod = &session.CurrentCandidates[0]
	} else {
		session.CurrentDisabled, session.CurrentEnabled = splitProblemScanCandidates(session.CurrentCandidates)
	}
	return nil
}

func advanceFixedProblemScan(session *ProblemModScanSession, stillExists bool) error {
	switch session.Phase {
	case problemScanPhaseFixedBaseline:
		if stillExists {
			session.Active = false
			session.Status = problemScanStatusFixedProblem
			session.Message = "只启用固定组时问题仍会复现。请先检查固定组，再重新开始查找。"
		} else if len(session.CurrentCandidates) == 0 {
			session.Active = false
			session.Status = problemScanStatusInconclusive
			session.Message = "固定组验证通过，当前没有其他候选 Mod 可供排查。"
		} else {
			prepareFixedProblemScanGroup(session)
		}
	case problemScanPhaseGroup:
		if !stillExists {
			if len(session.CurrentDisabled) == 0 {
				session.Active = false
				session.Status = problemScanStatusInconclusive
				session.Message = "分组验证均未复现问题，可能是多个 Mod 组合冲突，或问题无法稳定复现。"
				return nil
			}
			// 第一组未复现，先启用另一组实测，再决定是否缩小范围。
			session.CurrentCandidates = cloneProblemScanItems(session.CurrentDisabled)
			session.CurrentDisabled = nil
			session.CurrentEnabled = append(cloneProblemScanItems(session.FixedMods), session.CurrentCandidates...)
			session.Round++
			return nil
		}

		session.CurrentCandidates = problemScanItemsExcept(session.CurrentCandidates, session.CurrentDisabled)
		if len(session.CurrentCandidates) == 1 {
			session.Phase = problemScanPhaseCandidateAlone
			session.CurrentDisabled = nil
			session.CurrentEnabled = cloneProblemScanItems(session.CurrentCandidates)
			session.Round++
		} else {
			prepareFixedProblemScanGroup(session)
		}
	case problemScanPhaseCandidateAlone:
		if len(session.CurrentCandidates) != 1 {
			return fmt.Errorf("单独验证的候选 Mod 无效，请退出查找模式恢复原有设置")
		}
		session.Active = false
		session.Status = problemScanStatusFound
		session.SuspiciousMod = &session.CurrentCandidates[0]
		if stillExists {
			session.Finding = problemScanFindingIndividual
			session.Message = "该 Mod 单独启用时也会复现问题。"
		} else {
			session.Finding = problemScanFindingFixedConflict
			session.Message = "该 Mod 与固定组一起启用时会复现问题，单独启用时未复现。"
		}
	default:
		return fmt.Errorf("查找阶段无效，请退出查找模式恢复原有设置")
	}
	return nil
}

func prepareFixedProblemScanGroup(session *ProblemModScanSession) {
	disabled, enabled := splitProblemScanCandidates(session.CurrentCandidates)
	session.Phase = problemScanPhaseGroup
	session.CurrentDisabled = disabled
	session.CurrentEnabled = append(cloneProblemScanItems(session.FixedMods), enabled...)
	session.Round++
}

func (a *App) RestoreProblemModScan() (ProblemModScanSession, error) {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()

	session, err := a.loadProblemModScanSession()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return emptyProblemModScanSession(), nil
		}
		return emptyProblemModScanSession(), err
	}

	if err := a.finishProblemScan(&session); err != nil {
		return session, err
	}
	session.Active = false
	session.Status = problemScanStatusRestored
	return session, nil
}

func (a *App) finishProblemScan(session *ProblemModScanSession) error {
	if err := a.restoreProblemScanOriginalState(session); err != nil {
		return err
	}
	if err := a.deleteProblemModScanSession(); err != nil {
		return err
	}
	session.CurrentDisabled = nil
	session.CurrentEnabled = nil
	session.AppliedDisabled = nil
	session.UpdatedAt = time.Now().Format(time.RFC3339)
	return nil
}

func (a *App) recoverProblemScanRound(previous *ProblemModScanSession, changeErr error) error {
	if err := a.applyProblemScanRound(previous); err != nil {
		return errors.Join(changeErr, fmt.Errorf("恢复上一轮失败，请退出查找模式恢复原有设置: %w", err))
	}
	return changeErr
}

func (a *App) LaunchL4D2ForProblemScan() error {
	runtime.BrowserOpenURL(a.ctx, "steam://rungameid/550")
	return nil
}

func (a *App) hasActiveProblemModScanSession() bool {
	session, err := a.loadProblemModScanSession()
	return err == nil && session.Active && session.Status == problemScanStatusActive
}

func (a *App) applyProblemScanRound(session *ProblemModScanSession) error {
	if err := a.ensureProblemScanRoot(session); err != nil {
		return err
	}

	for _, item := range session.AppliedDisabled {
		if _, err := a.setProblemScanItemEnabled(item, false); err != nil {
			return fmt.Errorf("禁用 %s 失败: %w", item.Name, err)
		}
	}
	for _, item := range session.CurrentEnabled {
		if _, err := a.setProblemScanItemEnabled(item, true); err != nil {
			return fmt.Errorf("启用 %s 失败: %w", item.Name, err)
		}
	}

	if err := a.refreshProblemScanSessionPaths(session); err != nil {
		return err
	}
	return a.verifyProblemScanRoundApplied(session)
}

func (a *App) restoreProblemScanOriginalState(session *ProblemModScanSession) error {
	if err := a.ensureProblemScanRoot(session); err != nil {
		return err
	}
	for _, item := range session.OriginalEnabled {
		if _, err := a.setProblemScanItemEnabled(item, true); err != nil {
			return fmt.Errorf("恢复 %s 失败: %w", item.Name, err)
		}
	}
	return a.refreshProblemScanSessionPaths(session)
}

func (a *App) setProblemScanItemEnabled(item ProblemModScanItem, enabled bool) (ProblemModScanItem, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	currentPath, currentlyEnabled, err := a.resolveProblemScanItemPath(item)
	if err != nil {
		return item, err
	}
	if currentlyEnabled == enabled {
		item.Path = currentPath
		return item, nil
	}

	var newPath string
	if enabled {
		newPath = filepath.Join(a.rootDir, item.Name)
	} else {
		disabledDir := filepath.Join(a.rootDir, "disabled")
		if err := os.MkdirAll(disabledDir, 0755); err != nil {
			return item, err
		}
		newPath = filepath.Join(disabledDir, item.Name)
	}

	if _, err := os.Stat(newPath); err == nil {
		return item, fmt.Errorf("目标文件已存在: %s", newPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return item, err
	}

	if err := os.Rename(currentPath, newPath); err != nil {
		return item, err
	}
	a.handleSidecarFile(currentPath, newPath, "move")

	if cached, ok := a.vpkCache.Load(currentPath); ok {
		cache := cached.(*VPKFileCache)
		cache.File.Path = newPath
		cache.File.Enabled = enabled
		if enabled {
			cache.File.Location = "root"
		} else {
			cache.File.Location = "disabled"
		}
		a.vpkCache.Delete(currentPath)
		a.vpkCache.Store(newPath, cache)
	} else {
		a.vpkCache.Delete(currentPath)
	}

	item.Path = newPath
	return item, nil
}

func (a *App) verifyProblemScanRoundApplied(session *ProblemModScanSession) error {
	for _, item := range session.AppliedDisabled {
		_, currentlyEnabled, err := a.resolveProblemScanItemPath(item)
		if err != nil {
			return err
		}
		if currentlyEnabled {
			return fmt.Errorf("本轮禁用未生效: %s", item.Name)
		}
	}

	for _, item := range session.CurrentEnabled {
		_, currentlyEnabled, err := a.resolveProblemScanItemPath(item)
		if err != nil {
			return err
		}
		if !currentlyEnabled {
			return fmt.Errorf("本轮启用状态异常: %s", item.Name)
		}
	}
	if len(session.FixedMods) > 0 {
		return a.verifyProblemScanRootCount(len(session.CurrentEnabled))
	}
	return nil
}

func (a *App) verifyProblemScanRootCount(expected int) error {
	var paths []string
	if err := a.scanRootDirectory(a.rootDir, &paths); err != nil {
		return err
	}
	if len(paths) != expected {
		return fmt.Errorf("addons 根目录中的 Mod 列表已变化，请刷新后重试")
	}
	return nil
}

func (a *App) resolveProblemScanItemPath(item ProblemModScanItem) (string, bool, error) {
	if strings.TrimSpace(a.rootDir) == "" {
		return "", false, fmt.Errorf("请先选择 addons 目录")
	}

	rootPath := filepath.Join(a.rootDir, item.Name)
	disabledPath := filepath.Join(a.rootDir, "disabled", item.Name)

	rootMatches, rootExists, rootErr := problemScanPathMatches(rootPath, item)
	if rootErr != nil {
		return "", false, rootErr
	}
	disabledMatches, disabledExists, disabledErr := problemScanPathMatches(disabledPath, item)
	if disabledErr != nil {
		return "", false, disabledErr
	}

	if rootMatches && disabledMatches {
		return "", false, fmt.Errorf("发现重复文件，无法安全切换: %s", item.Name)
	}
	if rootMatches {
		return rootPath, true, nil
	}
	if disabledMatches {
		return disabledPath, false, nil
	}
	if rootExists || disabledExists {
		return "", false, fmt.Errorf("文件 %s 已被修改，查找会话已不安全", item.Name)
	}
	return "", false, fmt.Errorf("文件不存在: %s", item.Name)
}

func problemScanPathMatches(path string, item ProblemModScanItem) (bool, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false, nil
		}
		return false, false, err
	}
	if info.IsDir() {
		return false, true, nil
	}
	if item.Size > 0 && info.Size() != item.Size {
		return false, true, nil
	}
	if item.LastModified != "" && info.ModTime().Format(time.RFC3339) != item.LastModified {
		return false, true, nil
	}
	return true, true, nil
}

func (a *App) validateProblemScanItems(items []ProblemModScanItem) error {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := problemScanItemKey(item)
		if seen[key] {
			return fmt.Errorf("发现重复文件名，无法安全查找: %s", item.Name)
		}
		seen[key] = true

		rootPath := filepath.Join(a.rootDir, item.Name)
		if ok, exists, err := problemScanPathMatches(rootPath, item); err != nil {
			return err
		} else if !ok || !exists {
			return fmt.Errorf("文件状态已变化，请刷新后重试: %s", item.Name)
		}

		disabledPath := filepath.Join(a.rootDir, "disabled", item.Name)
		if _, exists, err := problemScanPathMatches(disabledPath, item); err != nil {
			return err
		} else if exists {
			return fmt.Errorf("disabled 目录中已存在同名文件，无法安全禁用: %s", item.Name)
		}
	}
	return nil
}

func (a *App) refreshProblemScanSessionPaths(session *ProblemModScanSession) error {
	updateList := func(items []ProblemModScanItem) error {
		for i := range items {
			path, _, err := a.resolveProblemScanItemPath(items[i])
			if err != nil {
				return err
			}
			items[i].Path = path
		}
		return nil
	}
	if err := updateList(session.FixedMods); err != nil {
		return err
	}
	if err := updateList(session.OriginalEnabled); err != nil {
		return err
	}
	if err := updateList(session.CurrentCandidates); err != nil {
		return err
	}
	if err := updateList(session.CurrentDisabled); err != nil {
		return err
	}
	if err := updateList(session.CurrentEnabled); err != nil {
		return err
	}
	if err := updateList(session.AppliedDisabled); err != nil {
		return err
	}
	if session.SuspiciousMod != nil {
		path, _, err := a.resolveProblemScanItemPath(*session.SuspiciousMod)
		if err == nil {
			session.SuspiciousMod.Path = path
		}
	}
	return nil
}

func (a *App) ensureProblemScanRoot(session *ProblemModScanSession) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if session.RootDir == "" {
		return fmt.Errorf("查找会话缺少 addons 目录")
	}
	if a.rootDir == "" {
		a.rootDir = session.RootDir
		return nil
	}
	if filepath.Clean(a.rootDir) != filepath.Clean(session.RootDir) {
		return fmt.Errorf("当前 addons 目录与查找会话不一致")
	}
	return nil
}

func (a *App) loadProblemModScanSession() (ProblemModScanSession, error) {
	a.ensureConfigPaths()
	var session ProblemModScanSession
	if err := readJSONFile(a.problemScanPath, &session); err != nil {
		return session, err
	}
	if session.Status == "" {
		session.Status = problemScanStatusActive
	}
	session.Active = session.Status == problemScanStatusActive
	return session, nil
}

func (a *App) saveProblemModScanSession(session ProblemModScanSession) error {
	a.ensureConfigPaths()
	dir := filepath.Dir(a.problemScanPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".problem-mod-scan-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Close(); err != nil {
		return err
	}
	if err := writeJSONFile("", temp.Name(), session); err != nil {
		return err
	}
	return os.Rename(temp.Name(), a.problemScanPath)
}

func (a *App) deleteProblemModScanSession() error {
	a.ensureConfigPaths()
	if err := os.Remove(a.problemScanPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func splitProblemScanCandidates(candidates []ProblemModScanItem) ([]ProblemModScanItem, []ProblemModScanItem) {
	items := cloneProblemScanItems(candidates)
	sortProblemScanItems(items)
	disableCount := len(items) / 2
	if disableCount == 0 && len(items) > 1 {
		disableCount = 1
	}
	disabled := cloneProblemScanItems(items[:disableCount])
	enabled := cloneProblemScanItems(items[disableCount:])
	return disabled, enabled
}

func problemScanItemsExcept(items []ProblemModScanItem, except []ProblemModScanItem) []ProblemModScanItem {
	excluded := make(map[string]bool, len(except))
	for _, item := range except {
		excluded[problemScanItemKey(item)] = true
	}

	result := make([]ProblemModScanItem, 0, len(items))
	for _, item := range items {
		if !excluded[problemScanItemKey(item)] {
			result = append(result, item)
		}
	}
	sortProblemScanItems(result)
	return result
}

func problemScanItemFromVPK(file VPKFile) ProblemModScanItem {
	return ProblemModScanItem{
		Name:          file.Name,
		Path:          file.Path,
		Size:          file.Size,
		LastModified:  file.LastModified,
		Title:         file.Title,
		PrimaryTag:    file.PrimaryTag,
		SecondaryTags: append([]string{}, file.SecondaryTags...),
		WorkshopID:    file.WorkshopID,
	}
}

func cloneProblemScanItems(items []ProblemModScanItem) []ProblemModScanItem {
	if items == nil {
		return []ProblemModScanItem{}
	}
	next := make([]ProblemModScanItem, len(items))
	for i, item := range items {
		next[i] = item
		next[i].SecondaryTags = append([]string{}, item.SecondaryTags...)
	}
	return next
}

func sortProblemScanItems(items []ProblemModScanItem) {
	sort.SliceStable(items, func(i, j int) bool {
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
}

func problemScanItemKey(item ProblemModScanItem) string {
	return strings.ToLower(item.Name)
}

func emptyProblemModScanSession() ProblemModScanSession {
	return ProblemModScanSession{
		Active:            false,
		Status:            problemScanStatusNone,
		OriginalEnabled:   []ProblemModScanItem{},
		CurrentCandidates: []ProblemModScanItem{},
		CurrentDisabled:   []ProblemModScanItem{},
		CurrentEnabled:    []ProblemModScanItem{},
		AppliedDisabled:   []ProblemModScanItem{},
	}
}
