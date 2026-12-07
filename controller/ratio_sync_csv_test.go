package controller

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestParseDesc(t *testing.T) {
	tests := []struct {
		desc     string
		wantType string
		wantCond string
	}{
		{"输入 - 默认", "输入", "默认"},
		{"文本输出 - 默认", "文本输出", "默认"},
		{"输入 - 输入长度(0, 512K]", "输入", "输入长度(0, 512K]"},
		{"缓存写入 (5m) - 默认", "缓存写入 (5m)", "默认"},
		{"视频时长 - 1080p 且 duration=6", "视频时长", "1080p 且 duration=6"},
		{"无分隔符", "无分隔符", ""},
		// 无空格分隔的峰谷时段格式（DeepSeek）
		{"输入-峰时 09:00-12:00、14:00-18:00（北京时间）", "输入", "峰时 09:00-12:00、14:00-18:00（北京时间）"},
		{"缓存-谷时 08:00-09:00、12:00-14:00、18:00-次日08:00（北京时间）", "缓存", "谷时 08:00-09:00、12:00-14:00、18:00-次日08:00（北京时间）"},
		{"文本输出-峰时 09:00-12:00（北京时间）", "文本输出", "峰时 09:00-12:00（北京时间）"},
		{"缓存读取-峰时 09:00-12:00（北京时间）", "缓存读取", "峰时 09:00-12:00（北京时间）"},
		// 前缀紧邻非分隔符时不应误匹配已知类型
		{"输入输出比 - 默认", "输入输出比", "默认"},
	}
	for _, tt := range tests {
		typ, cond := parseDesc(tt.desc)
		assert.Equal(t, tt.wantType, typ, "desc=%q", tt.desc)
		assert.Equal(t, tt.wantCond, cond, "desc=%q", tt.desc)
	}
}

func TestInjectDiscountClearRows(t *testing.T) {
	converted := map[string]any{
		billing_setting.BillingModeField: map[string]string{
			"m-clear":     "tiered_expr", // 本地 tiered_expr + 折扣 0.86，CSV 折扣为 1 → 应补覆盖项
			"m-keep":      "tiered_expr", // CSV 折扣 0.8 已产出 → 不动
			"m-none":      "tiered_expr", // 本地已是 1 → 无需补
			"m-new":       "tiered_expr", // 本地无记录 → 不补（新增模型）
			"m-ratio":     "tiered_expr", // 本地倍率计费、文件切成表达式计费 → 旧基础倍率必须重置
			"gpt-4o-mini": "tiered_expr", // 本地倍率等于内置默认表（0.075）→ 不算折扣，不清
		},
		"model_ratio": map[string]float64{"m-keep": 0.8},
	}
	localData := map[string]any{
		"model_ratio": map[string]any{
			"m-clear":     0.86,
			"m-keep":      0.9,
			"m-none":      1.0,
			"m-ratio":     15,
			"gpt-4o-mini": 0.075,
		},
		billing_setting.BillingModeField: map[string]any{
			"m-clear":     "tiered_expr",
			"m-keep":      "tiered_expr",
			"m-none":      "tiered_expr",
			"m-ratio":     "ratio",
			"gpt-4o-mini": "tiered_expr",
		},
	}

	injectDiscountClearRows(converted, localData)

	ratios := converted["model_ratio"].(map[string]float64)
	assert.Equal(t, 1.0, ratios["m-clear"])
	assert.Equal(t, 0.8, ratios["m-keep"])
	_, hasNone := ratios["m-none"]
	assert.False(t, hasNone)
	_, hasNew := ratios["m-new"]
	assert.False(t, hasNew)
	assert.Equal(t, 1.0, ratios["m-ratio"], "文件把模型切成表达式计费后，旧的基础倍率必须重置")
	_, hasDefault := ratios["gpt-4o-mini"]
	assert.False(t, hasDefault, "等于内置默认表的倍率不算折扣，不应被清")
}

// 折扣列决定 model_ratio 是否按文件覆盖：没有折扣列的文件不动本地折扣，
// 读到折扣列时以文件为准（1 表示无折扣，必须清掉本地旧折扣）。
func TestCSVDiscountFollowsFileColumn(t *testing.T) {
	ctx := context.Background()
	local := func(ratio float64) map[string]any {
		return map[string]any{
			"model_ratio":                    map[string]float64{"m": ratio},
			billing_setting.BillingModeField: map[string]string{"m": billing_setting.BillingModeTieredExpr},
			billing_setting.BillingExprField: map[string]string{"m": "p*71.2"},
		}
	}
	diffOf := func(csvData string) map[string]map[string]dto.DifferenceItem {
		rows, discountCol, err := parseCSVRows(strings.NewReader(csvData), ctx)
		require.NoError(t, err)
		converted, _, _, _, err := convertRowsToRatioData(rows, map[string]bool{"m": true}, ctx, 1)
		require.NoError(t, err)
		if discountCol {
			injectDiscountClearRows(converted, local(0.86))
		}
		return buildDifferences(local(0.86), []struct {
			name string
			data map[string]any
		}{{csvImportChannelName, converted}})
	}

	t.Run("无折扣列保留本地折扣", func(t *testing.T) {
		diff := diffOf("\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\"\n" +
			"m,m_input,输入-默认,71.2,百万 Token\n")
		_, has := diff["m"]["model_ratio"]
		assert.False(t, has, "没有折扣列时不应产生折扣差异")
	})

	t.Run("读到折扣以文件为准", func(t *testing.T) {
		diff := diffOf("\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\",\"折扣\"\n" +
			"m,m_input,输入-默认,71.2,百万 Token,0.7\n")
		require.Contains(t, diff["m"], "model_ratio")
		assert.Len(t, diff["m"], 1, "公式相同时仍应单独展示折扣差异")
		assert.InDelta(t, 0.7, diff["m"]["model_ratio"].Upstreams[csvImportChannelName], 1e-9)
	})

	t.Run("折扣为1清除本地折扣", func(t *testing.T) {
		diff := diffOf("\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\",\"折扣\"\n" +
			"m,m_input,输入-默认,71.2,百万 Token,1\n")
		require.Contains(t, diff["m"], "model_ratio")
		assert.InDelta(t, 1.0, diff["m"]["model_ratio"].Upstreams[csvImportChannelName], 1e-9)
	})
}

func TestParseTimePeriodCondition(t *testing.T) {
	t.Run("峰时多段", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("峰时 09:00-12:00、14:00-18:00（北京时间）")
		require.NoError(t, err)
		require.NotNil(t, tp)
		assert.Equal(t, "峰时", tp.Label)
		assert.Equal(t, "Asia/Shanghai", tp.Timezone)
		assert.Equal(t, []minuteRange{{Start: 540, End: 720}, {Start: 840, End: 1080}}, tp.Ranges)
	})

	t.Run("谷时跨午夜", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("谷时 08:00-09:00、12:00-14:00、18:00-次日08:00（北京时间）")
		require.NoError(t, err)
		require.NotNil(t, tp)
		assert.Equal(t, "谷时", tp.Label)
		assert.Equal(t, []minuteRange{{Start: 480, End: 540}, {Start: 720, End: 840}, {Start: 1080, End: 480}}, tp.Ranges)
	})

	t.Run("非整点与英文括号", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("off-peak 00:30-06:30 (北京时间)")
		require.NoError(t, err)
		require.NotNil(t, tp)
		assert.Equal(t, "off-peak", tp.Label)
		assert.Equal(t, []minuteRange{{Start: 30, End: 390}}, tp.Ranges)
	})

	t.Run("未标注时区默认北京时间", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("峰时 09:00-12:00")
		require.NoError(t, err)
		require.NotNil(t, tp)
		assert.Equal(t, "Asia/Shanghai", tp.Timezone)
	})

	t.Run("非时段条件返回nil", func(t *testing.T) {
		for _, cond := range []string{"", "默认", "输入长度(0, 512K]", "1080p 且 duration=6"} {
			tp, err := parseTimePeriodCondition(cond)
			assert.NoError(t, err, "cond=%q", cond)
			assert.Nil(t, tp, "cond=%q", cond)
		}
	})

	t.Run("每周加每日复合条件", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("谷时 每周：周六 00:00-周一 00:00；每日：12:00-14:00、18:00-次日09:00（北京时间）")
		require.NoError(t, err)
		require.NotNil(t, tp)
		// 标签必须干净，不得混入周级条件的残留文本
		assert.Equal(t, "谷时", tp.Label)
		assert.Equal(t, []minuteRange{{Start: 720, End: 840}, {Start: 1080, End: 540}}, tp.Ranges)
		// 周六 00:00 = 6*1440，周一 00:00 = 1*1440（跨周边界）
		assert.Equal(t, []minuteRange{{Start: 6 * 1440, End: 1 * 1440}}, tp.WeekRanges)
	})

	t.Run("全天时段视为无约束", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("标准 08:00-次日08:00（北京时间）")
		assert.NoError(t, err)
		assert.Nil(t, tp)
	})

	t.Run("指定时段日期范围", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("折扣 指定时段：2026-09-01 08:00 至 2026-12-01 08:00（北京时间）")
		require.NoError(t, err)
		require.NotNil(t, tp)
		assert.Equal(t, "折扣", tp.Label)
		assert.Empty(t, tp.Ranges)
		require.NotNil(t, tp.DateRange)
		assert.Equal(t, dateTimeRange{StartMD: 901, StartMins: 480, EndMD: 1201, EndMins: 480}, *tp.DateRange)
	})

	t.Run("指定时段起止顺序无效", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("折扣 指定时段：2026-12-01 08:00 至 2026-09-01 08:00（北京时间）")
		assert.Error(t, err)
		assert.Nil(t, tp)
	})

	t.Run("纯每周条件", func(t *testing.T) {
		tp, err := parseTimePeriodCondition("谷时 每周：周五 18:00-周一 08:00（北京时间）")
		require.NoError(t, err)
		require.NotNil(t, tp)
		assert.Equal(t, "谷时", tp.Label)
		assert.Empty(t, tp.Ranges)
		assert.Equal(t, []minuteRange{{Start: 5*1440 + 18*60, End: 1*1440 + 8*60}}, tp.WeekRanges)
	})

	t.Run("非法时段条件报错", func(t *testing.T) {
		for _, cond := range []string{
			"峰时 09:00-12:00（火星时间）",      // 未知时区
			"峰时 09:00-09:00（北京时间）",      // 起止相同
			"峰时 25:00-26:00（北京时间）",      // 超出合法时间
			"峰时 08:00-次日09:00（北京时间）",    // 次日标记但结束更晚
			"峰时 09:00-12:00 额外说明（北京时间）", // 尾部无法识别
			"09:00-12:00（北京时间）",         // 缺少标签
		} {
			tp, err := parseTimePeriodCondition(cond)
			assert.Error(t, err, "cond=%q", cond)
			assert.Nil(t, tp, "cond=%q", cond)
		}
	})
}

func TestTimePeriodExprCondition(t *testing.T) {
	mins := `hour("Asia/Shanghai") * 60 + minute("Asia/Shanghai")`

	normal := &timePeriodCond{Label: "峰时", Timezone: "Asia/Shanghai",
		Ranges: []minuteRange{{Start: 540, End: 720}, {Start: 840, End: 1080}}}
	assert.Equal(t,
		mins+" >= 540 && "+mins+" < 720 || "+mins+" >= 840 && "+mins+" < 1080",
		normal.exprCondition())

	crossMidnight := &timePeriodCond{Label: "谷时", Timezone: "Asia/Shanghai",
		Ranges: []minuteRange{{Start: 1080, End: 480}}}
	assert.Equal(t, mins+" >= 1080 || "+mins+" < 480", crossMidnight.exprCondition())

	weekly := &timePeriodCond{Label: "谷时", Timezone: "Asia/Shanghai",
		Ranges:     []minuteRange{{Start: 720, End: 840}},
		WeekRanges: []minuteRange{{Start: 6 * 1440, End: 1 * 1440}}}
	wm := `weekday("Asia/Shanghai") * 1440 + ` + mins
	assert.Equal(t,
		mins+" >= 720 && "+mins+" < 840 || "+wm+" >= 8640 || "+wm+" < 1440",
		weekly.exprCondition())

	dateRanged := &timePeriodCond{Label: "折扣", Timezone: "Asia/Shanghai",
		DateRange: &dateTimeRange{StartMD: 901, StartMins: 480, EndMD: 1201, EndMins: 480}}
	md := `month("Asia/Shanghai") * 100 + day("Asia/Shanghai")`
	assert.Equal(t,
		"("+md+" > 901 || "+md+" == 901 && "+mins+" >= 480) && ("+md+" < 1201 || "+md+" == 1201 && "+mins+" < 480)",
		dateRanged.exprCondition())
}

func TestParseTierUpperBound(t *testing.T) {
	tests := []struct {
		cond string
		want int64
	}{
		{"输入长度(0, 512K]", 512000},
		{"输入长度(512K, 1M]", 1000000},
		{"输入长度(0, 32K]", 32000},
		{"输入长度(32K, 128K]", 128000},
		{"输入长度(128K, 256K]", 256000},
		{"默认", 0},
		{"1080p 且 duration=6", 0},
		{"", 0},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, parseTierUpperBound(tt.cond), "cond=%q", tt.cond)
	}
}

func TestFormatPrice(t *testing.T) {
	assert.Equal(t, "4.2", formatPrice(4.2))
	assert.Equal(t, "0.0432", formatPrice(0.0432))
	assert.Equal(t, "0", formatPrice(0))
	assert.Equal(t, "16.8", formatPrice(16.8))
	assert.Equal(t, "0.3", formatPrice(0.1+0.2)) // 避免浮点尾巴
}

func TestParseCSVRows(t *testing.T) {
	ctx := context.Background()

	t.Run("标准解析含BOM", func(t *testing.T) {
		csvData := "\xEF\xBB\xBF\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\"\n" +
			"\"model-a\",\"unit-a\",\"输入 - 默认\",\"0.8\",\"百万 Token\"\n" +
			"\"model-a\",\"unit-b\",\"文本输出 - 默认\",\"2\",\"百万 Token\"\n"
		rows, _, err := parseCSVRows(strings.NewReader(csvData), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Equal(t, "model-a", rows[0].ModelID)
		assert.Equal(t, "输入 - 默认", rows[0].Desc)
		assert.InDelta(t, 0.8, rows[0].Price, 1e-9)
		assert.Equal(t, "百万 Token", rows[0].Unit)
	})

	t.Run("跳过无效价格行", func(t *testing.T) {
		csvData := "\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\"\n" +
			"\"model-a\",\"u\",\"输入 - 默认\",\"abc\",\"百万 Token\"\n" +
			"\"model-b\",\"u\",\"输入 - 默认\",\"-1\",\"百万 Token\"\n" +
			"\"model-c\",\"u\",\"输入 - 默认\",\"1.5\",\"百万 Token\"\n"
		rows, _, err := parseCSVRows(strings.NewReader(csvData), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "model-c", rows[0].ModelID)
	})

	t.Run("表头列数不足报错", func(t *testing.T) {
		_, _, err := parseCSVRows(strings.NewReader("\"a\",\"b\"\n"), ctx)
		require.Error(t, err)
	})
}

// buildXLSX 用与 CSV 相同的列结构生成内存 xlsx 内容
func buildXLSX(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	for i, row := range rows {
		for j, v := range row {
			cell, err := excelize.CoordinatesToCellName(j+1, i+1)
			require.NoError(t, err)
			require.NoError(t, f.SetCellValue(sheet, cell, v))
		}
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	return buf.Bytes()
}

func TestParseXLSXRows(t *testing.T) {
	ctx := context.Background()

	t.Run("标准解析数值价格", func(t *testing.T) {
		data := buildXLSX(t, [][]any{
			{"模型ID", "计费单元", "说明", "标价(元)", "单位"},
			{"model-a", "unit-a", "输入 - 默认", 0.8, "百万 Token"},
			{"model-a", "unit-b", "文本输出 - 默认", 2, "百万 Token"},
		})
		rows, _, err := parseXLSXRows(bytes.NewReader(data), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Equal(t, "model-a", rows[0].ModelID)
		assert.Equal(t, "输入 - 默认", rows[0].Desc)
		assert.InDelta(t, 0.8, rows[0].Price, 1e-9)
		assert.Equal(t, "百万 Token", rows[0].Unit)
	})

	t.Run("跳过无效价格行", func(t *testing.T) {
		data := buildXLSX(t, [][]any{
			{"模型ID", "计费单元", "说明", "标价(元)", "单位"},
			{"model-a", "u", "输入 - 默认", "abc", "百万 Token"},
			{"model-b", "u", "输入 - 默认", -1, "百万 Token"},
			{"model-c", "u", "输入 - 默认", 1.5, "百万 Token"},
		})
		rows, _, err := parseXLSXRows(bytes.NewReader(data), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "model-c", rows[0].ModelID)
	})

	t.Run("按表头定位含附加列的宽表", func(t *testing.T) {
		// 与真实 DeepSeek 导出一致：必需列分散在 14 列中（模型ID=0、说明=11、标价（元）=12、单位=13）
		data := buildXLSX(t, [][]any{
			{"模型ID", "模型介绍", "厂商", "模态类型", "输入模态", "输出模态", "上下文长度", "上下文缓存", "批量推理", "体验", "计费单元", "说明", "标价（元）", "单位"},
			{"deepseek-ai/DeepSeek-V3.2", "介绍...", "DeepSeek", "文本生成", "文本", "文本", "128K", "是", "否", "是", "DeepSeek-V3.2-input", "输入-默认", "2", "百万 Token"},
			{"deepseek-ai/DeepSeek-V3.2", "介绍...", "DeepSeek", "文本生成", "文本", "文本", "128K", "是", "否", "是", "DeepSeek-V3.2-output", "文本输出-默认", "3", "百万 Token"},
		})
		rows, _, err := parseXLSXRows(bytes.NewReader(data), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Equal(t, "deepseek-ai/DeepSeek-V3.2", rows[0].ModelID)
		assert.Equal(t, "输入-默认", rows[0].Desc)
		assert.InDelta(t, 2, rows[0].Price, 1e-9)
		assert.Equal(t, "百万 Token", rows[0].Unit)
	})

	t.Run("表头缺少必需列报错", func(t *testing.T) {
		data := buildXLSX(t, [][]any{{"a", "b"}})
		_, _, err := parseXLSXRows(bytes.NewReader(data), ctx)
		require.Error(t, err)
	})

	t.Run("非 xlsx 内容报错", func(t *testing.T) {
		_, _, err := parseXLSXRows(strings.NewReader("not an xlsx"), ctx)
		require.Error(t, err)
	})
}

func TestBuildTieredExpression(t *testing.T) {
	t.Run("单档无阶梯", func(t *testing.T) {
		tiers := map[string][]priceTier{
			"p":  {{UpperBound: 0, Price: 0.8}},
			"c":  {{UpperBound: 0, Price: 2}},
			"cr": {{UpperBound: 0, Price: 0.16}},
		}
		expr := buildTieredExpression(tiers)
		assert.Equal(t, "p*0.8 + c*2 + cr*0.16", expr)
	})

	t.Run("两档阶梯", func(t *testing.T) {
		tiers := map[string][]priceTier{
			"p":  {{UpperBound: 512000, Price: 4.2}, {UpperBound: 1000000, Price: 8.4}},
			"c":  {{UpperBound: 512000, Price: 16.8}, {UpperBound: 1000000, Price: 33.6}},
			"cr": {{UpperBound: 512000, Price: 0.84}, {UpperBound: 1000000, Price: 1.68}},
		}
		expr := buildTieredExpression(tiers)
		expected := `len <= 512000 ? tier("standard", p*4.2 + c*16.8 + cr*0.84) : (tier("long_context", p*8.4 + c*33.6 + cr*1.68))`
		assert.Equal(t, expected, expr)
	})

	t.Run("三档阶梯", func(t *testing.T) {
		tiers := map[string][]priceTier{
			"p": {{UpperBound: 32000, Price: 6}, {UpperBound: 128000, Price: 9}, {UpperBound: 256000, Price: 15}},
			"c": {{UpperBound: 32000, Price: 24}, {UpperBound: 128000, Price: 36}, {UpperBound: 256000, Price: 60}},
		}
		expr := buildTieredExpression(tiers)
		expected := `len <= 32000 ? tier("tier_1", p*6 + c*24) : (len <= 128000 ? tier("tier_2", p*9 + c*36) : (tier("tier_3", p*15 + c*60)))`
		assert.Equal(t, expected, expr)
	})

	t.Run("多模态变量", func(t *testing.T) {
		tiers := map[string][]priceTier{
			"p":     {{UpperBound: 0, Price: 0.3}},
			"c":     {{UpperBound: 0, Price: 2.5}},
			"img":   {{UpperBound: 0, Price: 0.3}},
			"img_o": {{UpperBound: 0, Price: 2.5}},
		}
		expr := buildTieredExpression(tiers)
		assert.Equal(t, "p*0.3 + c*2.5 + img*0.3 + img_o*2.5", expr)
	})

	t.Run("阶梯缺失变量回退默认档", func(t *testing.T) {
		// p 有阶梯，cr 只有默认档：各档位均使用 cr 默认价
		tiers := map[string][]priceTier{
			"p":  {{UpperBound: 512000, Price: 4.2}, {UpperBound: 1000000, Price: 8.4}},
			"cr": {{UpperBound: 0, Price: 0.84}},
		}
		expr := buildTieredExpression(tiers)
		expected := `len <= 512000 ? tier("standard", p*4.2 + cr*0.84) : (tier("long_context", p*8.4 + cr*0.84))`
		assert.Equal(t, expected, expr)
	})
}

func TestSelectRepresentativePrice(t *testing.T) {
	t.Run("默认档优先", func(t *testing.T) {
		candidates := []csvPriceRow{
			{Desc: "视频时长 - 720p", Price: 0.3},
			{Desc: "视频时长 - 默认", Price: 0.5},
			{Desc: "视频时长 - 1080p", Price: 0.58},
		}
		assert.InDelta(t, 0.5, selectRepresentativePrice(candidates), 1e-9)
	})

	t.Run("无默认取最高价", func(t *testing.T) {
		candidates := []csvPriceRow{
			{Desc: "视频时长 - 768p 且 duration=6", Price: 0.3333},
			{Desc: "视频时长 - 1080p 且 duration=6", Price: 0.5833},
		}
		assert.InDelta(t, 0.5833, selectRepresentativePrice(candidates), 1e-9)
	})
}

func TestBuildTokenPricing(t *testing.T) {
	ctx := context.Background()

	t.Run("简单模型出表达式", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 0.8, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 2, Unit: "百万 Token"},
			{Desc: "缓存 - 默认", Price: 0.16, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("model-a", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["model-a"])
		assert.Equal(t, "p*0.8 + c*2 + cr*0.16", result.billingExprs["model-a"])
		assert.Empty(t, result.modelPrices)
	})

	t.Run("免费模型出表达式零价", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 0, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 0, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("free-model", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["free-model"])
		assert.Equal(t, "p*0 + c*0", result.billingExprs["free-model"])
	})

	t.Run("阶梯模型出表达式", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 输入长度(0, 512K]", Price: 4.2, Unit: "百万 Token"},
			{Desc: "输入 - 输入长度(512K, 1M]", Price: 8.4, Unit: "百万 Token"},
			{Desc: "文本输出 - 输入长度(0, 512K]", Price: 16.8, Unit: "百万 Token"},
			{Desc: "文本输出 - 输入长度(512K, 1M]", Price: 33.6, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("tiered-model", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["tiered-model"])
		assert.Contains(t, result.billingExprs["tiered-model"], "len <= 512000")
		assert.Contains(t, result.billingExprs["tiered-model"], `tier("standard"`)
	})

	t.Run("多模态模型出表达式", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 0.3, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 2.5, Unit: "百万 Token"},
			{Desc: "图像输入 - 默认", Price: 0.3, Unit: "百万 Token"},
			{Desc: "图像输出 - 默认", Price: 2.5, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("mm-model", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["mm-model"])
		assert.Contains(t, result.billingExprs["mm-model"], "img*0.3")
		assert.Contains(t, result.billingExprs["mm-model"], "img_o*2.5")
	})

	t.Run("含cc1h模型出表达式", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 2.1, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 8.4, Unit: "百万 Token"},
			{Desc: "缓存读取 - 默认", Price: 0.21, Unit: "百万 Token"},
			{Desc: "缓存写入 (5m) - 默认", Price: 2.625, Unit: "百万 Token"},
			{Desc: "缓存写入 (1h) - 默认", Price: 4.2, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("cc1h-model", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["cc1h-model"])
		assert.Contains(t, result.billingExprs["cc1h-model"], "cc1h*4.2")
		assert.Contains(t, result.billingExprs["cc1h-model"], "cc*2.625")
	})

	t.Run("跳过缓存存储类型出表达式", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 0.15, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 0.6, Unit: "百万 Token"},
			{Desc: "缓存存储 (1h) - 默认", Price: 0.0000072, Unit: ""},
		}
		result := newCSVConvertResult()
		// 缓存存储行单位为空，在 buildModelPricing 层已被过滤；
		// 这里直接测试 buildTokenPricing 收到该行时也能正确跳过
		buildTokenPricing("gemini-model", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["gemini-model"])
		assert.Contains(t, result.billingExprs["gemini-model"], "p*0.15")
		assert.Contains(t, result.billingExprs["gemini-model"], "c*0.6")
	})

	t.Run("峰谷时段出时间条件表达式", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入-峰时 09:00-12:00、14:00-18:00（北京时间）", Price: 3, Unit: "百万 Token"},
			{Desc: "缓存-峰时 09:00-12:00、14:00-18:00（北京时间）", Price: 0.1, Unit: "百万 Token"},
			{Desc: "文本输出-峰时 09:00-12:00、14:00-18:00（北京时间）", Price: 9, Unit: "百万 Token"},
			{Desc: "输入-谷时 08:00-09:00、12:00-14:00、18:00-次日08:00（北京时间）", Price: 1.5, Unit: "百万 Token"},
			{Desc: "缓存-谷时 08:00-09:00、12:00-14:00、18:00-次日08:00（北京时间）", Price: 0.05, Unit: "百万 Token"},
			{Desc: "文本输出-谷时 08:00-09:00、12:00-14:00、18:00-次日08:00（北京时间）", Price: 4.5, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("deepseek-v4-flash-0731", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["deepseek-v4-flash-0731"])
		mins := `hour("Asia/Shanghai") * 60 + minute("Asia/Shanghai")`
		expected := mins + " >= 540 && " + mins + " < 720 || " + mins + " >= 840 && " + mins + " < 1080" +
			` ? tier("峰时", p*3 + c*9 + cr*0.1) : (tier("谷时", p*1.5 + c*4.5 + cr*0.05))`
		assert.Equal(t, expected, result.billingExprs["deepseek-v4-flash-0731"])

		// 可读价格行带时段后缀
		dispLines, ok := result.displayPrices["deepseek-v4-flash-0731"]["billing_expr"].([]displayPriceLine)
		require.True(t, ok)
		assert.Equal(t, []displayPriceLine{
			{Label: "Input price (峰时)", Value: "3 元/M"},
			{Label: "Output price (峰时)", Value: "9 元/M"},
			{Label: "Cache read price (峰时)", Value: "0.1 元/M"},
			{Label: "Input price (谷时)", Value: "1.5 元/M"},
			{Label: "Output price (谷时)", Value: "4.5 元/M"},
			{Label: "Cache read price (谷时)", Value: "0.05 元/M"},
		}, dispLines)
	})

	t.Run("时段与默认混合默认组兜底", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 2, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 8, Unit: "百万 Token"},
			{Desc: "输入-峰时 09:00-12:00（北京时间）", Price: 4, Unit: "百万 Token"},
			{Desc: "文本输出-峰时 09:00-12:00（北京时间）", Price: 16, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("mixed-model", rows, 1, result, ctx)
		mins := `hour("Asia/Shanghai") * 60 + minute("Asia/Shanghai")`
		expected := mins + " >= 540 && " + mins + " < 720" +
			` ? tier("峰时", p*4 + c*16) : (p*2 + c*8)`
		assert.Equal(t, expected, result.billingExprs["mixed-model"])
	})

	t.Run("时段组内长度阶梯", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入-峰时 09:00-12:00（北京时间） 输入长度(0, 512K]", Price: 3, Unit: "百万 Token"},
			{Desc: "输入-峰时 09:00-12:00（北京时间） 输入长度(512K, 1M]", Price: 6, Unit: "百万 Token"},
			{Desc: "输入-谷时 18:00-次日09:00（北京时间）", Price: 1.5, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("tiered-period-model", rows, 1, result, ctx)
		mins := `hour("Asia/Shanghai") * 60 + minute("Asia/Shanghai")`
		expected := mins + " >= 540 && " + mins + " < 720" +
			` ? (len <= 512000 ? tier("峰时 standard", p*3) : (tier("峰时 long_context", p*6)))` +
			` : (tier("谷时", p*1.5))`
		assert.Equal(t, expected, result.billingExprs["tiered-period-model"])
	})

	t.Run("同时段标签范围不一致跳过该行", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入-峰时 09:00-12:00（北京时间）", Price: 3, Unit: "百万 Token"},
			{Desc: "文本输出-峰时 09:00-13:00（北京时间）", Price: 9, Unit: "百万 Token"},
			{Desc: "文本输出-峰时 09:00-12:00（北京时间）", Price: 9, Unit: "百万 Token"},
			{Desc: "输入-谷时 18:00-次日09:00（北京时间）", Price: 1.5, Unit: "百万 Token"},
			{Desc: "文本输出-谷时 18:00-次日09:00（北京时间）", Price: 4.5, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("inconsistent-model", rows, 1, result, ctx)
		mins := `hour("Asia/Shanghai") * 60 + minute("Asia/Shanghai")`
		expected := mins + " >= 540 && " + mins + " < 720" +
			` ? tier("峰时", p*3 + c*9) : (tier("谷时", p*1.5 + c*4.5))`
		assert.Equal(t, expected, result.billingExprs["inconsistent-model"])
	})

	t.Run("无效时段条件行跳过其余保留", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入-峰时 09:00-12:00（火星时间）", Price: 3, Unit: "百万 Token"},
			{Desc: "输入 - 默认", Price: 2, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 8, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("bad-period-model", rows, 1, result, ctx)
		assert.Equal(t, "p*2 + c*8", result.billingExprs["bad-period-model"])
	})

	t.Run("组合条件行默认跳过不读取价格", func(t *testing.T) {
		// service_tier=Priority 等组合条件无法按段计费：默认跳过该行，不读取其价格
		rows := []csvPriceRow{
			{Desc: "输入 - 输入长度(0, 272K] 且 service_tier=Priority", Price: 4, Unit: "百万 Token"},
			{Desc: "输入 - 输入长度(0, 272K]", Price: 2, Unit: "百万 Token"},
			{Desc: "输入 - 输入长度(272K, UNLIMIT]", Price: 6, Unit: "百万 Token"},
			{Desc: "输入 - 输入长度(272K, UNLIMIT] 且 service_tier=Priority", Price: 8, Unit: "百万 Token"},
			{Desc: "文本输出 - 输入长度(0, 272K]", Price: 16, Unit: "百万 Token"},
			{Desc: "文本输出 - 输入长度(272K, UNLIMIT]", Price: 48, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("combo-tier-model", rows, 1, result, ctx)
		assert.Equal(t, "tiered_expr", result.billingModes["combo-tier-model"])
		expected := `len <= 272000 ? tier("standard", p*2 + c*16) : (tier("long_context", p*6 + c*48))`
		assert.Equal(t, expected, result.billingExprs["combo-tier-model"])
		require.Len(t, result.skipReasons["combo-tier-model"], 2)
		assert.Contains(t, result.skipReasons["combo-tier-model"][0], "unsupported_condition")
	})

	t.Run("组合条件为唯一价格行时无产出", func(t *testing.T) {
		// service_tier/generate_audio、输入长度×输出长度矩阵等组合条件行
		// 全部跳过后，模型不产出任何计费规则
		rows := []csvPriceRow{
			{Desc: "输入 - service_tier=flex 且 generate_audio=false", Price: 0.5, Unit: "百万 Token"},
			{Desc: "输入 - service_tier=default 且 generate_audio=false", Price: 1, Unit: "百万 Token"},
			{Desc: "视频输出 - service_tier=default 且 generate_audio=true", Price: 3, Unit: "百万 Token"},
			{Desc: "视频输出 - service_tier=default 且 generate_audio=false", Price: 2, Unit: "百万 Token"},
			{Desc: "输入 - 输入长度(0, 32K] 且 输出长度(0, 0.2K]", Price: 2, Unit: "百万 Token"},
			{Desc: "文本输出 - 输入长度(0, 32K] 且 输出长度(0.2K, 20M]", Price: 10, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("combo-only-model", rows, 1, result, ctx)
		_, hasExpr := result.billingExprs["combo-only-model"]
		assert.False(t, hasExpr)
		_, hasMode := result.billingModes["combo-only-model"]
		assert.False(t, hasMode)
		require.NotEmpty(t, result.skipReasons["combo-only-model"])
		for _, reason := range result.skipReasons["combo-only-model"] {
			assert.Contains(t, reason, "unsupported_condition")
		}
	})
}

func TestBuildFixedPricing(t *testing.T) {
	t.Run("单位优先级秒高于次", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "音频数量 - 默认", Price: 0.46875, Unit: "次"},
			{Desc: "视频时长 - 1080p 且 duration=6", Price: 0.5833, Unit: "秒"},
		}
		result := newCSVConvertResult()
		buildFixedPricing("vidu-model", rows, 1, result)
		assert.InDelta(t, 0.5833, result.modelPrices["vidu-model"], 1e-9)
	})

	t.Run("请求次数固定价", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "请求次数 - 默认", Price: 0.712, Unit: "次"},
		}
		result := newCSVConvertResult()
		buildFixedPricing("mj-model", rows, 1, result)
		assert.InDelta(t, 0.712, result.modelPrices["mj-model"], 1e-9)
	})
}

func TestConvertCSVToRatioData(t *testing.T) {
	ctx := context.Background()
	csvData := "\xEF\xBB\xBF\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\"\n" +
		"\"local-model\",\"u1\",\"输入 - 默认\",\"0.8\",\"百万 Token\"\n" +
		"\"local-model\",\"u2\",\"文本输出 - 默认\",\"2\",\"百万 Token\"\n" +
		"\"remote-model\",\"u3\",\"输入 - 默认\",\"1\",\"百万 Token\"\n" +
		"\"remote-model\",\"u4\",\"文本输出 - 默认\",\"4\",\"百万 Token\"\n" +
		"\"fixed-model\",\"u5\",\"请求次数 - 默认\",\"0.712\",\"次\"\n"

	localModels := map[string]bool{
		"local-model": true,
		"fixed-model": true,
	}

	converted, displayPrices, skipped, parseIssues, err := convertCSVToRatioData(strings.NewReader(csvData), localModels, ctx, 1)
	require.NoError(t, err)

	// remote-model 不在本地，应被跳过
	assert.Equal(t, []string{"remote-model"}, skipped)
	assert.Empty(t, parseIssues)

	// local-model 出表达式（不再出倍率）
	billingModes, ok := converted[billing_setting.BillingModeField].(map[string]string)
	require.True(t, ok)
	assert.Equal(t, "tiered_expr", billingModes["local-model"])
	_, hasRemote := billingModes["remote-model"]
	assert.False(t, hasRemote)

	exprs, ok := converted[billing_setting.BillingExprField].(map[string]string)
	require.True(t, ok)
	assert.Contains(t, exprs["local-model"], "p*0.8")
	assert.Contains(t, exprs["local-model"], "c*2")

	// 确认不再产出旧 model_ratio/completion_ratio 等倍率字段
	_, hasModelRatio := converted["model_ratio"]
	assert.False(t, hasModelRatio)
	_, hasCompletionRatio := converted["completion_ratio"]
	assert.False(t, hasCompletionRatio)
	_, hasCacheRatio := converted["cache_ratio"]
	assert.False(t, hasCacheRatio)
	_, hasCreateCacheRatio := converted["create_cache_ratio"]
	assert.False(t, hasCreateCacheRatio)

	// fixed-model 出固定价
	prices, ok := converted["model_price"].(map[string]float64)
	require.True(t, ok)
	assert.InDelta(t, 0.712, prices["fixed-model"], 1e-9)

	// 可读价格文本：表达式模型展示 Expression billing + 变量价格
	assert.Equal(t, "Expression billing", displayPrices["local-model"]["billing_mode"])
	dispLines, ok := displayPrices["local-model"]["billing_expr"].([]displayPriceLine)
	require.True(t, ok)
	assert.Equal(t, []displayPriceLine{
		{Label: "Input price", Value: "0.8 元/M"},
		{Label: "Output price", Value: "2 元/M"},
	}, dispLines)
	// 固定价模型带单位
	assert.Equal(t, "0.712 元/次", displayPrices["fixed-model"]["model_price"])
	// 被跳过模型无展示文本
	_, hasRemoteDisplay := displayPrices["remote-model"]
	assert.False(t, hasRemoteDisplay)
}

// 按站点货币（元）导入时：存储值换算成内部美元计价，可读展示仍是文件里的元价
func TestConvertCSVToRatioDataSiteCurrencyPrice(t *testing.T) {
	ctx := context.Background()
	csvData := "\xEF\xBB\xBF\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\"\n" +
		"\"token-model\",\"u1\",\"输入 - 默认\",\"4.2\",\"百万 Token\"\n" +
		"\"token-model\",\"u2\",\"文本输出 - 默认\",\"16.8\",\"百万 Token\"\n" +
		"\"fixed-model\",\"u3\",\"请求次数 - 默认\",\"0.712\",\"次\"\n" +
		"\"round-model\",\"u4\",\"请求次数 - 默认\",\"96\",\"次\"\n"

	localModels := map[string]bool{"token-model": true, "fixed-model": true, "round-model": true}
	const rate = 7.3

	converted, displayPrices, _, _, err := convertCSVToRatioData(
		strings.NewReader(csvData), localModels, ctx, 1/rate,
	)
	require.NoError(t, err)

	exprs, ok := converted[billing_setting.BillingExprField].(map[string]string)
	require.True(t, ok)
	// 表达式系数是 ÷汇率 后的美元单价，计费引擎按美元结算
	assert.Equal(
		t,
		"p*"+formatPrice(4.2/rate)+" + c*"+formatPrice(16.8/rate),
		exprs["token-model"],
	)

	prices, ok := converted["model_price"].(map[string]float64)
	require.True(t, ok)
	// 存储值乘回汇率必须还原成文件里的元价，否则展示会出现 96.0000005 这类尾数
	assert.InDelta(t, 0.712, prices["fixed-model"]*rate, 1e-12)
	assert.InDelta(t, 96, prices["round-model"]*rate, 1e-12)

	dispLines, ok := displayPrices["token-model"]["billing_expr"].([]displayPriceLine)
	require.True(t, ok)
	assert.Equal(t, []displayPriceLine{
		{Label: "Input price", Value: "4.2 元/M"},
		{Label: "Output price", Value: "16.8 元/M"},
	}, dispLines)
	assert.Equal(t, "0.712 元/次", displayPrices["fixed-model"]["model_price"])
	assert.Equal(t, "96 元/次", displayPrices["round-model"]["model_price"])
}

func TestCSVImportPriceScale(t *testing.T) {
	previous := operation_setting.USDExchangeRate
	t.Cleanup(func() { operation_setting.USDExchangeRate = previous })

	operation_setting.USDExchangeRate = 7.3
	assert.InDelta(t, 1, csvImportPriceScale("USD"), 1e-12)
	assert.InDelta(t, 1, csvImportPriceScale(" usd "), 1e-12)
	assert.InDelta(t, 1/7.3, csvImportPriceScale("CNY"), 1e-12)
	assert.InDelta(t, 1/7.3, csvImportPriceScale("site"), 1e-12)

	// 汇率无效时退回按美元解释，避免把价格全部算成 0
	operation_setting.USDExchangeRate = 0
	assert.InDelta(t, 1, csvImportPriceScale("CNY"), 1e-12)
}

func TestConvertCSVToRatioDataEmpty(t *testing.T) {
	ctx := context.Background()
	_, _, _, _, err := convertCSVToRatioData(strings.NewReader("\"a\",\"b\",\"c\",\"d\",\"e\"\n"), map[string]bool{}, ctx, 1)
	require.Error(t, err)
}

func TestConvertRowsToRatioDataParseIssues(t *testing.T) {
	ctx := context.Background()
	rows := []csvPriceRow{
		// 全部行带组合请求条件 → 全部跳过，零产出并上报
		{ModelID: "combined-model", Desc: "输入 - 输入长度(0, 32K] 且 输出长度(0, 0.2K]", Price: 2, Unit: "百万 Token"},
		{ModelID: "combined-model", Desc: "文本输出 - 输入长度(0, 32K] 且 输出长度(0, 0.2K]", Price: 8, Unit: "百万 Token"},
		// 部分行跳过 → 有产出但仍应提示
		{ModelID: "partial-model", Desc: "输入 - 默认", Price: 1, Unit: "百万 Token"},
		{ModelID: "partial-model", Desc: "缓存 - 1080p 且 duration=6", Price: 0.1, Unit: "百万 Token"},
		// 正常模型
		{ModelID: "ok-model", Desc: "输入 - 默认", Price: 1, Unit: "百万 Token"},
	}

	converted, _, _, parseIssues, err := convertRowsToRatioData(rows, map[string]bool{
		"combined-model": true, "partial-model": true, "ok-model": true,
	}, ctx, 1)
	require.NoError(t, err)

	issuesByModel := make(map[string]modelParseIssue)
	for _, issue := range parseIssues {
		issuesByModel[issue.Model] = issue
	}
	require.Len(t, parseIssues, 2)

	combined, ok := issuesByModel["combined-model"]
	require.True(t, ok)
	assert.Contains(t, combined.Reasons, "no_pricing_produced")
	assert.Contains(t, combined.Reasons[0], "unsupported_condition")
	_, hasCombined := converted[billing_setting.BillingExprField].(map[string]string)["combined-model"]
	assert.False(t, hasCombined, "组合条件行全跳过后不应产出计费表达式")

	partial, ok := issuesByModel["partial-model"]
	require.True(t, ok)
	assert.NotContains(t, partial.Reasons, "no_pricing_produced")
	assert.Contains(t, partial.Reasons[0], "unsupported_condition")
	partialExpr := converted[billing_setting.BillingExprField].(map[string]string)["partial-model"]
	assert.Equal(t, "p*1", partialExpr, "组合条件行跳过，仅保留默认档")

	_, hasOk := issuesByModel["ok-model"]
	assert.False(t, hasOk)
}

func TestBuildExprDisplayLines(t *testing.T) {
	// 单档：每个变量一条价格行
	single := map[string][]priceTier{
		"p":  {{Price: 4.2}},
		"c":  {{Price: 16.8}},
		"cr": {{Price: 0.84}},
	}
	assert.Equal(t, []displayPriceLine{
		{Label: "Input price", Value: "4.2 元/M"},
		{Label: "Output price", Value: "16.8 元/M"},
		{Label: "Cache read price", Value: "0.84 元/M"},
	}, buildExprDisplayLines(single))

	// 阶梯：多档价格按档位升序以 / 分隔（每档均有明确上限，如 (512K, 1M] → 1000000）
	tiered := map[string][]priceTier{
		"p": {{UpperBound: 512000, Price: 4.2}, {UpperBound: 1000000, Price: 8.4}},
		"c": {{UpperBound: 512000, Price: 16.8}, {UpperBound: 1000000, Price: 33.6}},
	}
	assert.Equal(t, []displayPriceLine{
		{Label: "Input price", Value: "4.2/8.4 元/M"},
		{Label: "Output price", Value: "16.8/33.6 元/M"},
	}, buildExprDisplayLines(tiered))

	// 同价档位合并：各档价格相同只显示一个值
	samePriced := map[string][]priceTier{
		"p": {{UpperBound: 512000, Price: 35.6}, {UpperBound: 1000000, Price: 35.6}},
	}
	assert.Equal(t, []displayPriceLine{
		{Label: "Input price", Value: "35.6 元/M"},
	}, buildExprDisplayLines(samePriced))

	// 多模态变量按固定顺序输出
	multimodal := map[string][]priceTier{
		"img": {{Price: 1.5}},
		"p":   {{Price: 2}},
		"c":   {{Price: 8}},
	}
	assert.Equal(t, []displayPriceLine{
		{Label: "Input price", Value: "2 元/M"},
		{Label: "Output price", Value: "8 元/M"},
		{Label: "Image input price", Value: "1.5 元/M"},
	}, buildExprDisplayLines(multimodal))
}

func TestDiscountDisplay(t *testing.T) {
	assert.Equal(t, "6 折", discountDisplay(0.6))
	assert.Equal(t, "6.5 折", discountDisplay(0.65))
	assert.Equal(t, "9.9 折", discountDisplay(0.99))
}

func TestParseCSVRowsDiscountColumn(t *testing.T) {
	ctx := context.Background()

	t.Run("无折扣列默认1", func(t *testing.T) {
		csvData := "\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\"\n" +
			"\"model-a\",\"u\",\"输入 - 默认\",\"0.8\",\"百万 Token\"\n"
		rows, discountCol, err := parseCSVRows(strings.NewReader(csvData), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, 1.0, rows[0].Discount)
		assert.False(t, discountCol, "无折扣列时不应触发折扣覆盖语义")
	})

	t.Run("解析折扣系数", func(t *testing.T) {
		csvData := "\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\",\"折扣\"\n" +
			"\"model-a\",\"u\",\"输入 - 默认\",\"0.8\",\"百万 Token\",\"0.6\"\n" +
			"\"model-a\",\"u\",\"文本输出 - 默认\",\"2\",\"百万 Token\",\"\"\n" +
			"\"model-b\",\"u\",\"输入 - 默认\",\"1\",\"百万 Token\",\"1\"\n"
		rows, discountCol, err := parseCSVRows(strings.NewReader(csvData), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 3)
		assert.True(t, discountCol)
		assert.InDelta(t, 0.6, rows[0].Discount, 1e-9)
		assert.Equal(t, 1.0, rows[1].Discount, "空单元格按 1 处理")
		assert.Equal(t, 1.0, rows[2].Discount)
	})

	t.Run("非法折扣按1且保留行", func(t *testing.T) {
		csvData := "\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\",\"折扣\"\n" +
			"\"model-a\",\"u\",\"输入 - 默认\",\"0.8\",\"百万 Token\",\"abc\"\n" +
			"\"model-b\",\"u\",\"输入 - 默认\",\"1\",\"百万 Token\",\"0\"\n" +
			"\"model-c\",\"u\",\"输入 - 默认\",\"1\",\"百万 Token\",\"-0.5\"\n" +
			"\"model-d\",\"u\",\"输入 - 默认\",\"1\",\"百万 Token\",\"1.2\"\n"
		rows, _, err := parseCSVRows(strings.NewReader(csvData), ctx)
		require.NoError(t, err)
		require.Len(t, rows, 4, "非法折扣不应丢弃整行")
		for _, r := range rows {
			assert.Equal(t, 1.0, r.Discount, "model=%s", r.ModelID)
		}
	})
}

func TestResolveModelDiscount(t *testing.T) {
	ctx := context.Background()

	t.Run("全为1返回1", func(t *testing.T) {
		rows := []csvPriceRow{{Discount: 1}, {Discount: 1}}
		assert.Equal(t, 1.0, resolveModelDiscount("m", rows, ctx))
	})

	t.Run("取首个非1值", func(t *testing.T) {
		// 只在首行填折扣，其余行留空（解析为 1）
		rows := []csvPriceRow{{Discount: 0.6}, {Discount: 1}, {Discount: 1}}
		assert.InDelta(t, 0.6, resolveModelDiscount("m", rows, ctx), 1e-9)
	})

	t.Run("不一致取首个非1值", func(t *testing.T) {
		rows := []csvPriceRow{{Discount: 0.6}, {Discount: 0.6}, {Discount: 0.8}}
		assert.InDelta(t, 0.6, resolveModelDiscount("m", rows, ctx), 1e-9)
	})
}

func TestBuildTokenPricingWithDiscount(t *testing.T) {
	ctx := context.Background()

	t.Run("折扣写入modelRatio折扣位", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 8, Unit: "百万 Token"},
			{Desc: "文本输出 - 默认", Price: 28, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("glm-5.2", rows, 0.6, result, ctx)
		// 表达式系数保持标价
		assert.Equal(t, "p*8 + c*28", result.billingExprs["glm-5.2"])
		assert.InDelta(t, 0.6, result.modelRatios["glm-5.2"], 1e-9)
		assert.Equal(t, "6 折", result.displayPrices["glm-5.2"]["model_ratio"])
	})

	t.Run("折扣为1不写modelRatio", func(t *testing.T) {
		rows := []csvPriceRow{
			{Desc: "输入 - 默认", Price: 8, Unit: "百万 Token"},
		}
		result := newCSVConvertResult()
		buildTokenPricing("model-a", rows, 1, result, ctx)
		_, has := result.modelRatios["model-a"]
		assert.False(t, has)
		_, hasDisplay := result.displayPrices["model-a"]["model_ratio"]
		assert.False(t, hasDisplay)
	})
}

func TestBuildFixedPricingWithDiscount(t *testing.T) {
	// 固定价模型折扣折进 model_price
	rows := []csvPriceRow{
		{Desc: "请求次数 - 默认", Price: 0.8, Unit: "次"},
	}
	result := newCSVConvertResult()
	buildFixedPricing("mj-model", rows, 0.5, result)
	assert.InDelta(t, 0.4, result.modelPrices["mj-model"], 1e-9)
	assert.Equal(t, "0.4 元/次", result.displayPrices["mj-model"]["model_price"])
	// 固定价模型不走 modelRatio 折扣位
	_, has := result.modelRatios["mj-model"]
	assert.False(t, has)
}

func TestConvertCSVToRatioDataWithDiscount(t *testing.T) {
	ctx := context.Background()
	csvData := "\xEF\xBB\xBF\"模型ID\",\"计费单元\",\"说明\",\"标价(元)\",\"单位\",\"折扣\"\n" +
		"\"local-model\",\"u1\",\"输入 - 默认\",\"0.8\",\"百万 Token\",\"0.6\"\n" +
		"\"local-model\",\"u2\",\"文本输出 - 默认\",\"2\",\"百万 Token\",\"0.6\"\n" +
		"\"plain-model\",\"u3\",\"输入 - 默认\",\"1\",\"百万 Token\",\"\"\n" +
		"\"fixed-model\",\"u4\",\"请求次数 - 默认\",\"0.712\",\"次\",\"0.5\"\n"

	localModels := map[string]bool{
		"local-model": true,
		"plain-model": true,
		"fixed-model": true,
	}

	converted, displayPrices, _, _, err := convertCSVToRatioData(strings.NewReader(csvData), localModels, ctx, 1)
	require.NoError(t, err)

	// 折扣模型：表达式保持标价，model_ratio 输出折扣
	exprs, ok := converted[billing_setting.BillingExprField].(map[string]string)
	require.True(t, ok)
	assert.Contains(t, exprs["local-model"], "p*0.8")
	modelRatios, ok := converted["model_ratio"].(map[string]float64)
	require.True(t, ok)
	assert.InDelta(t, 0.6, modelRatios["local-model"], 1e-9)
	_, hasPlain := modelRatios["plain-model"]
	assert.False(t, hasPlain, "折扣为 1 的模型不应输出 model_ratio")
	_, hasFixed := modelRatios["fixed-model"]
	assert.False(t, hasFixed, "固定价模型折扣折进价格，不输出 model_ratio")

	// 固定价模型折后价
	prices, ok := converted["model_price"].(map[string]float64)
	require.True(t, ok)
	assert.InDelta(t, 0.356, prices["fixed-model"], 1e-9)

	// 可读折扣行
	assert.Equal(t, "6 折", displayPrices["local-model"]["model_ratio"])
}
