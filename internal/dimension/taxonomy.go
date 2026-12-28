package dimension

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// OtherKey 是所有无法映射到固定维度的内容兜底维度。
// 它不参与用户偏好权重统计，避免"其他"因为长尾标签过多而挤占真实兴趣。
const OtherKey = "other"

// Dimension 是一个固定的一级内容维度。
// 维度体系可以代码内置、从 YAML/JSON 文件加载或从配置传入；
// 运行期只读，标签通过关键词映射到维度，不能自由生长出新的维度。
type Dimension struct {
	Key      string   `json:"key" yaml:"key"`
	Name     string   `json:"name" yaml:"name"`
	Keywords []string `json:"keywords,omitempty" yaml:"keywords"`
}

// taxonomyFile 是磁盘维度文件的格式；只包含维度定义，不包含运行时字段。
type taxonomyFile struct {
	Dimensions []Dimension `json:"dimensions" yaml:"dimensions"`
}

type keywordEntry struct {
	keyword string
	key     string
}

// Taxonomy 维护维度定义与关键词索引，进程内只读，可安全并发使用。
type Taxonomy struct {
	dimensions []Dimension
	byKey      map[string]Dimension
	keywords   []keywordEntry
}

// Default 返回内置维度体系，覆盖短视频主流内容域。
// 生产环境应从 YAML/JSON 文件加载，此处仅作兜底。
func Default() *Taxonomy {
	return New([]Dimension{
		// —— 自然与动物 ——
		{Key: "nature", Name: "自然风景", Keywords: []string{"自然", "风景", "航拍", "山川", "湖泊", "河流", "草原", "日落", "星空", "极光", "风光", "scenery", "landscape", "sunset", "starry", "aurora"}},
		{Key: "forest", Name: "森林植被", Keywords: []string{"森林", "丛林", "树林", "雨林", "绿植", "植物", "草木", "花海", "flower", "forest", "jungle", "tree"}},
		{Key: "seaside", Name: "海边海岛", Keywords: []string{"海边", "海滩", "海洋", "沙滩", "海浪", "潜水", "海岛", "冲浪", "beach", "sea", "ocean", "island", "surf", "dive"}},
		{Key: "wildlife", Name: "野生动物", Keywords: []string{"野生动物", "野生", "狮子", "老虎", "大象", "长颈鹿", "熊猫", "考拉", "鹰", "wildlife", "safari"}},
		{Key: "pets", Name: "萌宠日常", Keywords: []string{"宠物", "萌宠", "养猫", "养狗", "撸猫", "猫咪", "狗狗", "仓鼠", "兔子", "鹦鹉", "pet", "cat", "dog", "kitten", "puppy"}},
		{Key: "aquatic", Name: "水生生物", Keywords: []string{"鱼", "鲨鱼", "海豚", "鲸鱼", "珊瑚", "水母", "水族", "aquatic", "shark", "dolphin", "whale"}},

		// —— 美食与生活 ——
		{Key: "food", Name: "美食烹饪", Keywords: []string{"美食", "做饭", "烹饪", "食谱", "餐厅", "小吃", "料理", "家常菜", "探店", "烧烤", "火锅", "咖啡", "甜品", "烘焙", "food", "cooking", "recipe", "bbq", "hotpot", "coffee", "dessert"}},
		{Key: "home", Name: "家居装修", Keywords: []string{"家居", "装修", "搬家", "收纳", "清洁", "打扫", "软装", "design", "home", "interior", "decor", "cleaning"}},
		{Key: "craft", Name: "手工DIY", Keywords: []string{"手工", "DIY", "木工", "陶艺", "编织", "刺绣", "折纸", "craft", "diy", "woodworking"}},
		{Key: "gardening", Name: "园艺种植", Keywords: []string{"园艺", "种植", "种菜", "养花", "多肉", "阳台", "garden", "gardening"}},

		// —— 运动与健康 ——
		{Key: "fitness", Name: "健身运动", Keywords: []string{"健身", "增肌", "减脂", "力量", "gym", "fitness", "bodybuilding"}},
		{Key: "running", Name: "跑步骑行", Keywords: []string{"跑步", "马拉松", "骑行", "自行车", "慢跑", "trail", "running", "cycling", "marathon"}},
		{Key: "ballgame", Name: "球类运动", Keywords: []string{"篮球", "足球", "排球", "羽毛球", "乒乓球", "网球", "台球", "basketball", "soccer", "football", "tennis", "badminton"}},
		{Key: "water_sports", Name: "水上运动", Keywords: []string{"游泳", "跳水", "帆船", "皮划艇", "冲浪", "漂流", "swimming", "diving", "sailing", "kayaking"}},
		{Key: "winter_sports", Name: "冰雪运动", Keywords: []string{"滑雪", "滑冰", "冰壶", "snowboard", "ski", "skate"}},
		{Key: "yoga", Name: "瑜伽拉伸", Keywords: []string{"瑜伽", "普拉提", "冥想", "拉伸", "yoga", "pilates", "meditation"}},
		{Key: "outdoor", Name: "户外探险", Keywords: []string{"户外", "徒步", "登山", "露营", "攀岩", "野营", "背包客", "outdoor", "hiking", "climbing", "camping", "trekking"}},
		{Key: "health", Name: "健康养生", Keywords: []string{"养生", "保健", "中医", "按摩", "睡眠", "健康", "wellness", "health", "tcm"}},

		// —— 音乐与表演 ——
		{Key: "music", Name: "音乐歌曲", Keywords: []string{"音乐", "歌曲", "唱歌", "翻唱", "民谣", "摇滚", "说唱", "古典", "爵士", "流行", "music", "song", "cover", "folk", "rock", "rap", "hiphop"}},
		{Key: "instrument", Name: "乐器演奏", Keywords: []string{"吉他", "钢琴", "小提琴", "大提琴", "架子鼓", "古筝", "二胡", "琵琶", "乐器", "guitar", "piano", "violin", "drum"}},
		{Key: "dance", Name: "舞蹈", Keywords: []string{"舞蹈", "编舞", "街舞", "芭蕾", "民族舞", "宅舞", "dance", "choreography", "ballet", "kpop"}},
		{Key: "performance", Name: "舞台表演", Keywords: []string{"舞台", "演唱会", "livehouse", "相声", "小品", "脱口秀", "表演", "concert", "standup", "theater"}},

		// —— 游戏与二次元 ——
		{Key: "mobile_game", Name: "手机游戏", Keywords: []string{"手游", "原神", "王者荣耀", "和平精英", "王者", "吃鸡", "mobile", "gacha"}},
		{Key: "pc_game", Name: "PC与主机游戏", Keywords: []string{"Steam", "主机游戏", "电竞", "MOBA", "FPS", "开放世界", "playstation", "xbox", "nintendo", "steam", "esports"}},
		{Key: "anime", Name: "动漫二次元", Keywords: []string{"动漫", "动画", "番剧", "国漫", "日漫", "二次元", "cosplay", "anime", "manga", "cos", "doujin"}},

		// —— 影视与综艺 ——
		{Key: "movie", Name: "电影", Keywords: []string{"电影", "院线", "影评", "片段", "解说", "movie", "film", "cinema", "review"}},
		{Key: "tv", Name: "电视剧", Keywords: []string{"电视剧", "国产剧", "美剧", "韩剧", "日剧", "剧情", "tv", "drama", "series"}},
		{Key: "variety", Name: "综艺真人秀", Keywords: []string{"综艺", "真人秀", "访谈", "脱口秀", "variety", "reality", "talkshow"}},

		// —— 科技与数码 ——
		{Key: "tech", Name: "科技前沿", Keywords: []string{"科技", "人工智能", "AI", "机器人", "航天", "量子", "AGI", "tech", "technology", "robot", "space"}},
		{Key: "gadget", Name: "数码产品", Keywords: []string{"数码", "手机", "电脑", "笔记本", "耳机", "相机", "平板", "评测", "开箱", "iPhone", "Android", "laptop", "headphone", "camera", "unboxing"}},
		{Key: "coding", Name: "编程开发", Keywords: []string{"编程", "代码", "程序员", "开发", "AI编程", "开源", "coding", "programming", "developer", "opensource", "github"}},

		// —— 时尚与美妆 ——
		{Key: "fashion", Name: "时尚穿搭", Keywords: []string{"时尚", "穿搭", "OOTD", "搭配", "潮流", "球鞋", "fashion", "ootd", "style", "sneaker"}},
		{Key: "beauty", Name: "美妆护肤", Keywords: []string{"美妆", "化妆", "护肤", "彩妆", "口红", "粉底", "发型", "美甲", "beauty", "makeup", "skincare", "lipstick", "nail"}},
		{Key: "jewelry", Name: "珠宝配饰", Keywords: []string{"珠宝", "首饰", "手表", "包袋", "奢侈品", "jewelry", "watch", "bag", "luxury"}},

		// —— 教育与知识 ——
		{Key: "education", Name: "学习教育", Keywords: []string{"学习", "课程", "考试", "考研", "高考", "留学", "英语", "教育", "education", "learning", "exam", "study"}},
		{Key: "science", Name: "科普知识", Keywords: []string{"科普", "知识", "科学", "冷知识", "实验", "纪录片", "science", "documentary", "experiment"}},
		{Key: "history", Name: "历史人文", Keywords: []string{"历史", "古代", "文化", "人物", "遗址", "博物馆", "history", "ancient", "culture", "museum"}},

		// —— 旅行与探索 ——
		{Key: "travel_domestic", Name: "国内旅行", Keywords: []string{"国内游", "中国", "西藏", "新疆", "云南", "成都", "攻略", "旅行", "旅游", "travel", "tour", "guide"}},
		{Key: "travel_abroad", Name: "境外旅行", Keywords: []string{"出境游", "日本", "韩国", "欧洲", "泰国", "美国", "法国", "意大利", "overseas", "abroad", "japan", "korea"}},

		// —— 汽车与出行 ——
		{Key: "car", Name: "汽车新车", Keywords: []string{"汽车", "新车", "电动车", "特斯拉", "新能源车", "SUV", "轿车", "car", "tesla", "ev", "suv", "sedan"}},
		{Key: "car_mod", Name: "改装自驾", Keywords: []string{"改装车", "自驾", "越野", "房车", "改装", "offroad", "selfdriving", "vanlife", "rv"}},
		{Key: "motorcycle", Name: "摩托车", Keywords: []string{"摩托车", "机车", "骑行", "moto", "motorcycle", "bike"}},

		// —— 职场与商业 ——
		{Key: "career", Name: "职场求职", Keywords: []string{"职场", "求职", "面试", "简历", "副业", "跳槽", "工作", "career", "job", "interview", "resume", "sidehustle"}},
		{Key: "business", Name: "创业商业", Keywords: []string{"创业", "生意", "商业", "投资人", "融资", "产品", "startup", "business", "vc"}},
		{Key: "finance", Name: "财经理财", Keywords: []string{"理财", "基金", "股票", "A股", "美股", "crypto", "比特币", "经济", "finance", "stock", "fund", "crypto", "bitcoin"}},
		{Key: "realestate", Name: "房产家居", Keywords: []string{"房产", "买房", "装修", "户型", "样板间", "realestate", "house", "homebuying"}},

		// —— 亲子与家庭 ——
		{Key: "parenting", Name: "亲子育儿", Keywords: []string{"育儿", "亲子", "宝宝", "婴儿", "早教", "parenting", "baby", "toddler", "parent"}},
		{Key: "kids", Name: "儿童内容", Keywords: []string{"儿歌", "动画", "绘本", "玩具", "乐高", "kids", "children", "toy", "lego", "preschool"}},

		// —— 幽默与才艺 ——
		{Key: "comedy", Name: "搞笑幽默", Keywords: []string{"搞笑", "段子", "沙雕", "整活", "恶搞", "reaction", "comedy", "funny", "humor", "parody"}},
		{Key: "talent", Name: "才艺绝活", Keywords: []string{"才艺", "绝活", "技能", "手艺", "技巧", "talent", "skill", "trick"}},

		// —— 小众领域 ——
		{Key: "military", Name: "军事武器", Keywords: []string{"军事", "武器", "军队", "飞机", "坦克", "航母", "war", "military", "weapon", "aircraft", "tank"}},
		{Key: "space", Name: "宇宙航天", Keywords: []string{"宇宙", "航天", "火箭", "卫星", "宇航员", "黑洞", "space", "rocket", "astronaut", "blackhole"}},
		{Key: "poker", Name: "棋牌桌游", Keywords: []string{"象棋", "围棋", "麻将", "扑克", "桌游", "chess", "go", "mahjong", "poker", "boardgame"}},
		{Key: "collection", Name: "收藏潮玩", Keywords: []string{"收藏", "文玩", "古董", "钱币", "潮玩", "盲盒", "手办", "collection", "antique", "figure", "blindbox"}},
		{Key: "occult", Name: "命理玄学", Keywords: []string{"星座", "塔罗", "占卜", "风水", "八字", "星盘", "zodiac", "tarot", "astrology", "horoscope"}},

		// —— 新闻与社会 ——
		{Key: "news", Name: "新闻时事", Keywords: []string{"新闻", "时事", "热点", "报道", "news", "currentevents", "report"}},
		{Key: "social", Name: "社会百态", Keywords: []string{"社会", "奇闻", "事件", "social", "humaninterest"}},

		// —— 生活方式 ——
		{Key: "vlog", Name: "日常vlog", Keywords: []string{"vlog", "日常", "记录", "我的一天", "校园生活", "上班族", "mylife"}},
		{Key: "asmr", Name: "ASMR", Keywords: []string{"ASMR", "助眠", "耳语", "白噪音", "sleeppodcast", "whisper"}},

		{Key: OtherKey, Name: "其他"},
	})
}

// FromFile 从磁盘加载维度定义。支持 .yaml/.yml/.json；文件格式：
//
//	dimensions:
//	  - key: forest
//	    name: 森林
//	    keywords: [森林, 丛林, forest]
//
// 文件缺失时返回 error，由调用方决定是否回退 Default()。
func FromFile(path string) (*Taxonomy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("taxonomy: read %s: %w", path, err)
	}

	var file taxonomyFile
	switch {
	case strings.HasSuffix(strings.ToLower(path), ".json"):
		if err := json.Unmarshal(data, &file); err != nil {
			return nil, fmt.Errorf("taxonomy: parse json %s: %w", path, err)
		}
	default:
		if err := yaml.Unmarshal(data, &file); err != nil {
			return nil, fmt.Errorf("taxonomy: parse yaml %s: %w", path, err)
		}
	}
	if len(file.Dimensions) == 0 {
		return nil, fmt.Errorf("taxonomy: file %s contains 0 dimensions", path)
	}
	return New(file.Dimensions), nil
}

// FromConfig 合并配置中的维度定义：文件优先，其次传入的显式列表，最后 Default() 兜底。
func FromConfig(file string, extra []Dimension) *Taxonomy {
	if file != "" {
		if t, err := FromFile(file); err == nil {
			return t
		}
	}
	if len(extra) > 0 {
		return New(extra)
	}
	return Default()
}

// New 构造维度体系；总是补齐"其他"兜底维度，并对关键词按长度降序建立索引，
// 保证"海边露营"优先命中"海边"而不是更短的关键词。
func New(dimensions []Dimension) *Taxonomy {
	t := &Taxonomy{
		byKey: make(map[string]Dimension, len(dimensions)+1),
	}
	hasOther := false
	for _, dim := range dimensions {
		key := strings.TrimSpace(dim.Key)
		if key == "" {
			continue
		}
		dim.Key = key
		if _, exists := t.byKey[key]; exists {
			continue
		}
		if key == OtherKey {
			hasOther = true
		}
		if dim.Name == "" {
			dim.Name = key
		}
		t.dimensions = append(t.dimensions, dim)
		t.byKey[key] = dim
	}
	if !hasOther {
		other := Dimension{Key: OtherKey, Name: "其他"}
		t.dimensions = append(t.dimensions, other)
		t.byKey[OtherKey] = other
	}

	for _, dim := range t.dimensions {
		for _, keyword := range dim.Keywords {
			keyword = strings.ToLower(strings.TrimSpace(keyword))
			if keyword == "" {
				continue
			}
			t.keywords = append(t.keywords, keywordEntry{keyword: keyword, key: dim.Key})
		}
	}
	sort.SliceStable(t.keywords, func(i, j int) bool {
		return len([]rune(t.keywords[i].keyword)) > len([]rune(t.keywords[j].keyword))
	})
	return t
}

// All 返回全部维度，顺序与定义一致。
func (t *Taxonomy) All() []Dimension {
	if t == nil {
		return nil
	}
	return append([]Dimension(nil), t.dimensions...)
}

// Lookup 按维度 key 查询定义。
func (t *Taxonomy) Lookup(key string) (Dimension, bool) {
	if t == nil {
		return Dimension{}, false
	}
	dim, ok := t.byKey[key]
	return dim, ok
}

// Has 判断维度是否存在。
func (t *Taxonomy) Has(key string) bool {
	if t == nil {
		return false
	}
	_, ok := t.byKey[key]
	return ok
}

// Map 把单个标签或文本映射到维度 key；无法命中时返回空串。
// 中文按子串匹配，英文按词边界匹配，避免 "cat" 命中 "category"。
func (t *Taxonomy) Map(text string) string {
	if t == nil {
		return ""
	}
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	for _, entry := range t.keywords {
		if containsKeyword(text, entry.keyword) {
			return entry.key
		}
	}
	return ""
}

// MapTexts 把多段文本映射为去重后的维度 key 列表，按首次出现顺序返回。
func (t *Taxonomy) MapTexts(texts ...string) []string {
	if t == nil || len(texts) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(texts))
	result := make([]string, 0, len(texts))
	for _, text := range texts {
		key := t.Map(text)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, key)
	}
	return result
}

// Normalize 过滤非法维度与负权重，并把剩余权重归一化到总和为 1。
// 没有有效权重时返回 nil，调用方据此视为"无维度偏好"。
func (t *Taxonomy) Normalize(weights map[string]float64) map[string]float64 {
	if t == nil || len(weights) == 0 {
		return nil
	}
	filtered := make(map[string]float64, len(weights))
	total := 0.0
	for key, weight := range weights {
		// "其他"是兜底内容池，不参与用户偏好权重。
		if key == OtherKey || weight <= 0 || !t.Has(key) {
			continue
		}
		filtered[key] = weight
		total += weight
	}
	if total <= 0 {
		return nil
	}
	normalized := make(map[string]float64, len(filtered))
	for key, weight := range filtered {
		normalized[key] = weight / total
	}
	return normalized
}

// containsKeyword 判断文本是否包含关键词。
// 纯 ASCII 关键词要求两侧不是字母或数字，避免英文短词的子串误命中。
func containsKeyword(text, keyword string) bool {
	if !isASCII(keyword) {
		return strings.Contains(text, keyword)
	}
	index := strings.Index(text, keyword)
	for index >= 0 {
		leftOK := index == 0 || !isAlnum(text[index-1])
		end := index + len(keyword)
		rightOK := end >= len(text) || !isAlnum(text[end])
		if leftOK && rightOK {
			return true
		}
		next := strings.Index(text[index+1:], keyword)
		if next < 0 {
			return false
		}
		index += next + 1
	}
	return false
}

func isASCII(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] > 127 {
			return false
		}
	}
	return true
}

func isAlnum(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
}

// Round 把权重保留固定小数位，便于画像展示与稳定比较。
func Round(value float64, digits int) float64 {
	if digits <= 0 {
		return math.Round(value)
	}
	scale := math.Pow(10, float64(digits))
	return math.Round(value*scale) / scale
}
