// Package rules 实现绝缘判定规则引擎：
// 基于任务冻结的规则快照与天气快照，对分级施压读数进行判定，
// 并汇总任务结论、计算规则版本差异。
package rules

import (
	"fmt"
	"sort"
	"strconv"

	"airfield/internal/apperr"
	"airfield/internal/domain"
)

// JudgeResult 单条读数的判定结果。
type JudgeResult struct {
	Pass      bool    `json:"pass"`
	Threshold float64 `json:"threshold"` // 实际生效阈值（含天气修正）
}

// Judge 按规则快照与天气等级判定一条读数。
// voltage 必须是规则中定义的级次；weatherLevel 为 1~5。
func Judge(content domain.RuleContent, weatherLevel int, voltage int, mohm float64) (JudgeResult, error) {
	if err := domain.ValidateWeatherLevel(weatherLevel); err != nil {
		return JudgeResult{}, err
	}
	idx := -1
	for i, l := range content.Levels {
		if l.Voltage == voltage {
			idx = i
			break
		}
	}
	if idx < 0 {
		return JudgeResult{}, apperr.Validationf("电压级次 %dV 未在规则中定义", voltage)
	}
	multiplier, ok := content.WeatherMultiplier[strconv.Itoa(weatherLevel)]
	if !ok {
		return JudgeResult{}, apperr.Validationf("规则缺少天气等级 %d 的修正系数", weatherLevel)
	}
	threshold := content.Levels[idx].MinMohm * multiplier
	return JudgeResult{Pass: mohm >= threshold, Threshold: threshold}, nil
}

// CheckVoltageProgression 校验分级施压顺序：同一区段的读数必须
// 按规则级次由低到高依次采集，不得跳级、不得回退、不得重复。
// recordedLevels 为该任务内此区段已记录（含草稿与封存）的级次集合。
func CheckVoltageProgression(snap *domain.RuleSnapshot, recordedLevels []int, next int) error {
	idx := snap.LevelIndex(next)
	if idx < 0 {
		return apperr.Validationf("电压级次 %dV 未在规则快照中定义", next)
	}
	seen := map[int]bool{}
	maxIdx := -1
	for _, lv := range recordedLevels {
		i := snap.LevelIndex(lv)
		if i >= 0 {
			seen[i] = true
			if i > maxIdx {
				maxIdx = i
			}
		}
	}
	if seen[idx] {
		return apperr.Conflictf("区段已存在 %dV 级次读数，不得重复采集", next)
	}
	if idx <= maxIdx {
		return apperr.Conflictf("级次不得回退：已完成 %dV，不能再采集 %dV",
			snap.Content.Levels[maxIdx].Voltage, next)
	}
	if idx > maxIdx+1 {
		return apperr.Conflictf("级次不得跳跃：当前进度 %s，下一允许级次为 %dV，请求 %dV",
			progressLabel(snap, maxIdx), snap.Content.Levels[maxIdx+1].Voltage, next)
	}
	return nil
}

func progressLabel(snap *domain.RuleSnapshot, maxIdx int) string {
	if maxIdx < 0 {
		return "尚未采集"
	}
	return fmt.Sprintf("已完成 %dV", snap.Content.Levels[maxIdx].Voltage)
}

// MissingItem 任务完成前缺失的区段-级次。
type MissingItem struct {
	SegmentID string `json:"segment_id"`
	Voltage   int    `json:"voltage"`
}

// ConclusionInput 汇总结论所需的数据。
type ConclusionInput struct {
	Topology *domain.TopologySnapshot
	Rule     *domain.RuleSnapshot
	Readings []domain.Reading // 任务内全部封存读数
}

// CheckCompleteness 校验任务是否满足完成条件：
// 每个必测区段都必须拥有全部级次的封存读数。
func CheckCompleteness(in ConclusionInput) []MissingItem {
	sealed := map[string]map[int]bool{}
	for _, r := range in.Readings {
		if r.Status != domain.ReadingSealed {
			continue
		}
		if sealed[r.SegmentID] == nil {
			sealed[r.SegmentID] = map[int]bool{}
		}
		sealed[r.SegmentID][r.VoltageLevel] = true
	}
	var missing []MissingItem
	for _, seg := range in.Topology.RequiredSegments() {
		for _, lv := range in.Rule.VoltageLevels() {
			if !sealed[seg.ID][lv] {
				missing = append(missing, MissingItem{SegmentID: seg.ID, Voltage: lv})
			}
		}
	}
	return missing
}

// Conclude 汇总任务结论：全部必测区段 × 全部级次封存读数均合格则为 pass，
// 任一不合格则为 fail。调用前须保证 CheckCompleteness 无缺失。
func Conclude(in ConclusionInput) domain.Conclusion {
	for _, r := range in.Readings {
		if r.Status == domain.ReadingSealed && r.Judged == domain.JudgedFail {
			return domain.ConclusionFail
		}
	}
	return domain.ConclusionPass
}

// DiffItem 规则版本差异条目。
type DiffItem struct {
	SegmentID     string  `json:"segment_id"`
	VoltageLevel  int     `json:"voltage_level"`
	Mohm          float64 `json:"resistance_mohm"`
	FromJudged    string  `json:"from_judged"`
	ToJudged      string  `json:"to_judged"`
	FromThreshold float64 `json:"from_threshold"`
	ToThreshold   float64 `json:"to_threshold"`
}

// DiffResult 两个规则版本对同一批读数的判定差异。
type DiffResult struct {
	FromRuleCode string     `json:"from_rule_code"`
	ToRuleCode   string     `json:"to_rule_code"`
	Total        int        `json:"total"`
	Changed      int        `json:"changed"`
	Items        []DiffItem `json:"items"`
}

// Diff 用两份规则内容重新判定同一批（区段, 级次, 电阻, 天气）样本，输出差异。
// samples 的电压若在某个版本中未定义，则该侧判定记为 "undefined"。
func Diff(fromCode, toCode string, from, to domain.RuleContent, weatherLevel int, samples []domain.Reading) DiffResult {
	res := DiffResult{FromRuleCode: fromCode, ToRuleCode: toCode}
	judgeSafe := func(c domain.RuleContent, voltage int, mohm float64) (string, float64) {
		r, err := Judge(c, weatherLevel, voltage, mohm)
		if err != nil {
			return "undefined", 0
		}
		if r.Pass {
			return string(domain.JudgedPass), r.Threshold
		}
		return string(domain.JudgedFail), r.Threshold
	}
	for _, s := range samples {
		fj, ft := judgeSafe(from, s.VoltageLevel, s.ResistanceMohm)
		tj, tt := judgeSafe(to, s.VoltageLevel, s.ResistanceMohm)
		res.Total++
		if fj != tj {
			res.Changed++
			res.Items = append(res.Items, DiffItem{
				SegmentID: s.SegmentID, VoltageLevel: s.VoltageLevel,
				Mohm: s.ResistanceMohm, FromJudged: fj, ToJudged: tj,
				FromThreshold: ft, ToThreshold: tt,
			})
		}
	}
	sort.Slice(res.Items, func(i, j int) bool {
		if res.Items[i].SegmentID != res.Items[j].SegmentID {
			return res.Items[i].SegmentID < res.Items[j].SegmentID
		}
		return res.Items[i].VoltageLevel < res.Items[j].VoltageLevel
	})
	return res
}
