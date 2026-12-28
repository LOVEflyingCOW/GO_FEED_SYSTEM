package experiment

import (
	"hash/fnv"
	"strconv"
)

// Split 是按账号稳定分桶的百分比实验。
// percent 为 0 时全部进入对照组，100 时全部进入实验组，便于快速回滚。
type Split struct {
	name    string
	percent int
}

// NewPercentSplit 创建一个实验；percent 超出 0-100 时按边界截断。
func NewPercentSplit(name string, percent int) *Split {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	return &Split{name: name, percent: percent}
}

func (s *Split) Name() string {
	if s == nil {
		return ""
	}
	return s.name
}

func (s *Split) Percent() int {
	if s == nil {
		return 0
	}
	return s.percent
}

// Enrolled 判断账号是否进入实验组；未注入实验或百分比为 100 时视为全量。
func (s *Split) Enrolled(accountID uint) bool {
	if s == nil {
		return true
	}
	if s.percent <= 0 {
		return false
	}
	if s.percent >= 100 {
		return true
	}
	return Bucket(s.name, accountID) < s.percent
}

// Variant 返回账号所属分组，便于日志与指标标注。
func (s *Split) Variant(accountID uint) string {
	if s.Enrolled(accountID) {
		return "treatment"
	}
	return "control"
}

// Bucket 把账号稳定映射到 0-99；实验名参与哈希，避免不同实验命中同一批账号。
func Bucket(name string, accountID uint) int {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(name))
	_, _ = hasher.Write([]byte(":"))
	_, _ = hasher.Write([]byte(strconv.FormatUint(uint64(accountID), 10)))
	return int(hasher.Sum32() % 100)
}
