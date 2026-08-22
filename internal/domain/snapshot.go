package domain

import "time"

// SegmentSnap 拓扑快照中的区段条目。
type SegmentSnap struct {
	ID       string `json:"id"`
	Seq      int    `json:"seq"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

// TopologySnapshot 任务启用时冻结的回路拓扑快照。
type TopologySnapshot struct {
	CircuitID string        `json:"circuit_id"`
	FrozenAt  time.Time     `json:"frozen_at"`
	Segments  []SegmentSnap `json:"segments"`
}

// RequiredSegments 返回快照中的必测区段。
func (s *TopologySnapshot) RequiredSegments() []SegmentSnap {
	var out []SegmentSnap
	for _, seg := range s.Segments {
		if seg.Required {
			out = append(out, seg)
		}
	}
	return out
}

// FindSegment 在快照中查找区段。
func (s *TopologySnapshot) FindSegment(id string) *SegmentSnap {
	for i := range s.Segments {
		if s.Segments[i].ID == id {
			return &s.Segments[i]
		}
	}
	return nil
}

// ContainsSegment 判断区段是否属于冻结的拓扑快照（任务启用时已纳入）。
// 任务只能采集快照内区段的读数；启用后新增或删除的实时区段不得污染原轮次。
func (s *TopologySnapshot) ContainsSegment(segmentID string) bool {
	if s == nil || segmentID == "" {
		return false
	}
	return s.FindSegment(segmentID) != nil
}

// WeatherSnapshot 任务启用时冻结的天气快照。
type WeatherSnapshot struct {
	RegionID    string    `json:"region_id"`
	Level       int       `json:"level"`
	EffectiveAt time.Time `json:"effective_at"`
	FrozenAt    time.Time `json:"frozen_at"`
}

// RuleSnapshot 任务启用时冻结的判定规则快照。
type RuleSnapshot struct {
	RuleVersionID string      `json:"rule_version_id"`
	Code          string      `json:"code"`
	FrozenAt      time.Time   `json:"frozen_at"`
	Content       RuleContent `json:"content"`
}

// VoltageLevels 返回规则快照中的电压级次序列（升序）。
func (s *RuleSnapshot) VoltageLevels() []int {
	out := make([]int, 0, len(s.Content.Levels))
	for _, l := range s.Content.Levels {
		out = append(out, l.Voltage)
	}
	return out
}

// LevelIndex 返回电压级次在序列中的下标，不存在返回 -1。
func (s *RuleSnapshot) LevelIndex(voltage int) int {
	for i, l := range s.Content.Levels {
		if l.Voltage == voltage {
			return i
		}
	}
	return -1
}
