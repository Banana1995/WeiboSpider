package ledger

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
)

const mcpContractVersion = "2026-11-29"

// These annotations travel with the actual input schema: help text, diagnostics
// and field discovery cannot maintain a different list of required fields.
func mcpField(schema mcpSchema, label, unit, source, question string) mcpSchema {
	schema["x-ledger-label"], schema["x-ledger-unit"] = label, unit
	schema["x-ledger-source"], schema["x-ledger-question"] = source, question
	if schema["description"] == nil {
		schema["description"] = label
	}
	return schema
}

func mcpFinancial(scale string, positive bool, description, label, unit, question string) mcpSchema {
	s := mcpField(mcpNumber(scale), label, unit, "user", question)
	s["description"], s["x-ledger-positive"] = description, positive
	return s
}

func mcpWriteSchema(tool string) mcpSchema {
	if tool == brokerAccountTool {
		return brokerAccountSchema()
	}
	p := mcpWriteProperties()
	required := []string{"request_id", "account_id", "expected_version"}
	switch tool {
	case repairApplyTool:
		delete(p, "source_ref")
		p["switch_request_id"] = mcpField(mcpID("原币种切换的稳定业务请求ID"), "原切换请求", "", "ledger", "通过已保存的切换凭证核对原请求ID。")
		p["plan_digest"] = mcpField(mcpSchema{"type": "string", "pattern": "^[a-f0-9]{64}$"}, "预览清单摘要", "", "ledger", "调用ledger_preview_settlement_repair核对原值并读取plan_digest和stock_version。")
		p["reason"] = mcpField(mcpString("已核对的恢复原因", 512), "更正原因", "", "user", "为什么要恢复这些结算证据？")
		return mcpObject(p, append(required, "switch_request_id", "plan_digest", "reason")...)
	case assetWriteTool:
		delete(p, "expected_version")
		p["date"] = mcpValueProperties(false)["date"]
		p["currency"] = mcpField(mcpEnum("CNY", "HKD", "USD"), "观察值币种", "ISO 4217", "user", "这项估值使用什么币种？")
		p["amount"] = mcpFinancial("2", false, "确认的资产估值，允许确认为零", "资产估值", "观察值币种", "该日期、该统计范围的资产金额是多少？")
		p["scope"] = mcpField(mcpEnum("positions_only", "positions_and_cash"), "统计范围", "", "user", "只统计持仓市值，还是包含券商现金？")
		p["note"] = mcpValueProperties(false)["note"]
		return mcpObject(p, "account_id", "request_id", "date", "amount", "scope")
	case currencyTool:
		p["currency"] = mcpField(mcpEnum("CNY", "HKD", "USD"), "目标本位币", "ISO 4217", "user", "账户要切换到哪种本位币？")
		p["expected_version"] = mcpField(mcpSchema{"type": "string", "pattern": "^[1-9][0-9]{0,18}$"}, "账户版本", "", "ledger", "读取账户资料里的version，不是持仓版本。")
		p["reason"] = mcpField(mcpString("切换本位币的原因", 512), "变更原因", "", "user", "为什么切换本位币？")
		return mcpObject(p, append(required, "currency", "reason")...)
	case brokerChannelTool:
		p["channel"] = mcpField(mcpString("该账户唯一券商渠道的完整名称", 128), "券商渠道", "", "user", "这个投资账户唯一的券商渠道叫什么？")
		p["reason"] = mcpField(mcpString("用户确认调整渠道的原因", 512), "更正原因", "", "user", "为什么要统一该账户的渠道？")
		return mcpObject(p, append(required, "channel", "reason")...)
	case flowCreateTool, flowEditTool:
		p["currency"] = mcpField(mcpEnum("CNY", "HKD", "USD"), "记录原币", "ISO 4217", "user", "原记录使用什么币种？创建时省略按当时账户币种，编辑时省略保留原币。")
		p["amount"] = mcpFinancial("2", true, "原币金额，正数；方向单独填写", "实际金额", "记录原币", "这笔转入或转出的原币金额是多少？")
		p["direction"] = mcpField(mcpEnum("in", "out"), "转账方向", "", "user", "钱是从账户外转入，还是转出到外部？")
		p["date"] = mcpValueProperties(false)["date"]
		p["note"], p["channel"] = mcpValueProperties(false)["note"], mcpValueProperties(false)["channel"]
		if tool == flowCreateTool {
			delete(p, "expected_version")
			return mcpObject(p, "request_id", "account_id", "date", "direction", "amount")
		}
		p["record_id"] = mcpField(mcpID("目标账户资金流水ID"), "账户流水ID", "", "ledger", "用ledger_list_account_cash_flows定位准确记录。")
		oldAssets := mcpFinancial("2", false, "更正已有总资产时必须匹配原记录的金额；首次补空值时省略", "原总资产", "原记录币种", "从原流水读取 total_assets；已记录的零也须明确传零。")
		oldAssets["x-ledger-source"] = "ledger"
		p["post_flow_assets"] = mcpField(mcpObject(mcpSchema{
			"expected_amount": oldAssets,
			"amount":          mcpFinancial("2", false, "该笔流水完成后的全部资产估值，可为零", "流水后总资产", "原记录币种", "按已确认的估值范围，这笔流水后的资产是多少？"),
			"currency":        mcpField(mcpEnum("CNY", "HKD", "USD"), "估值币种", "ISO 4217", "ledger", "从原账户流水读取币种；与本位币不同时按当日参考汇率换算。"),
			"scope":           mcpField(mcpEnum("positions_only", "positions_and_cash"), "估值范围", "", "user", "估值仅含持仓，还是也包含现金？"),
		}, "amount", "currency", "scope"), "流水后总资产", "", "user", "首次补空值省略 expected_amount；更正已有估值用 action:replace，并提供刚读到的原总资产 expected_amount。只改估值。")
		p["action"] = mcpField(mcpEnum("replace", "void", setNoteAction), "操作", "", "user", "只改备注用set_note；保留并修改金额或日期用replace；作废用void。")
		p["expected_version"] = mcpField(mcpSchema{"type": "string", "pattern": "^[1-9][0-9]{0,18}$"}, "流水版本", "", "ledger", "读取该笔账户流水的version。不要使用持仓版本。")
		p["reason"] = mcpField(mcpSchema{"type": "string", "minLength": 1, "maxLength": 512, "x-ledger-nonblank": true}, "更正原因", "", "user", "为什么需要更正这笔转账？")
		schema := mcpObject(p, "request_id", "account_id", "record_id", "expected_version", "reason")
		schema["dependentRequired"] = map[string][]string{"amount": {"direction"}, "direction": {"amount"}}
		schema["dependentSchemas"] = mcpSchema{
			"post_flow_assets": mcpSchema{
				"properties": mcpSchema{"action": mcpSchema{"const": "replace"}},
				"if":         mcpSchema{"properties": mcpSchema{"post_flow_assets": mcpSchema{"required": []string{"expected_amount"}}}},
				"then":       mcpSchema{"required": []string{"action"}},
				"not":        mcpSchema{"anyOf": []any{mcpSchema{"required": []string{"date"}}, mcpSchema{"required": []string{"amount"}}, mcpSchema{"required": []string{"direction"}}, mcpSchema{"required": []string{"currency"}}, mcpSchema{"required": []string{"channel"}}, mcpSchema{"required": []string{"note"}}}},
			},
		}
		return schema
	case "ledger_record_trade":
		mcpMerge(p, mcpValueProperties(false))
		p["instrument"] = mcpInstrumentSchema()
		p["side"] = mcpField(mcpEnum("buy", "sell"), "买卖方向", "", "user", "这笔交易是买入还是卖出？")
		p["mode"] = mcpField(mcpEnum("trade", "complete_opening"), "记账模式", "", "user", "这是普通成交，还是补录已有待补录持仓的初始买入？")
		p["mode"].(mcpSchema)["description"] = "省略表示trade；complete_opening仅用于已有待补录持仓，必须有完整实际成交事实"
		return mcpObject(p, append(required, "instrument", "side", "date", "quantity", "price", "fee", "currency")...)
	case "ledger_record_dividend":
		mcpMerge(p, mcpValueProperties(true))
		p["instrument"] = mcpInstrumentSchema()
		return mcpObject(p, append(required, "instrument", "date", "amount", "currency")...)
	case "ledger_record_dividend_tax":
		mcpMerge(p, mcpValueProperties(true))
		p["amount"] = mcpFinancial("2", true, "实际扣缴的股息红利税金额，证券币种，正数，最多2位小数；账本按现金扣除处理", "扣缴金额", "证券币种", "这笔股息红利税实际扣了多少？请填正数，方向由账本按扣除处理。")
		p["instrument"] = mcpInstrumentSchema()
		return mcpObject(p, append(required, "instrument", "date", "amount", "currency")...)
	case "ledger_record_closed":
		p["instrument"] = mcpInstrumentSchema()
		p["channel"] = mcpField(mcpString("券商账户（渠道）名称，最多128字节；历史已清仓所属渠道", 128), "券商渠道", "", "user", "这笔历史已清仓记录属于哪个券商账户？")
		p["opened_on"] = mcpDate("该轮次首次买入日期，YYYY-MM-DD")
		p["closed_on"] = mcpDate("该轮次清仓完成日期，YYYY-MM-DD，不能晚于当前业务日")
		p["quantity"] = mcpFinancial("6", true, "该轮次累计买入并已全部卖出的股数，正数，最多6位小数", "清仓股数", "股", "这一轮累计成交了多少股？")
		p["income"] = mcpFinancial("2", false, "券商页面累计收入，账户币种，最多2位小数", "累计收入", "账户币种", "券商页面显示的累计收入是多少？")
		p["expense"] = mcpFinancial("2", false, "券商页面累计支出，账户币种，最多2位小数", "累计支出", "账户币种", "券商页面显示的累计支出是多少？")
		p["fees"] = mcpFinancial("2", false, "券商页面累计交易费用，账户币种，最多2位小数", "交易费用", "账户币种", "券商页面显示的交易费用合计是多少？")
		p["profit"] = mcpField(mcpSchema{"type": "string", "pattern": `^-?[0-9]+(?:\.[0-9]{1,2})?$`, "description": "券商页面总盈亏，账户币种，可负，最多2位小数", "maxLength": 32}, "总盈亏", "账户币种", "user", "券商页面显示的总盈亏是多少？亏损用负数。")
		p["profit_rate"] = mcpField(mcpSchema{"type": "string", "pattern": `^-?[0-9]{1,20}(?:\.[0-9]{1,2})?$`, "description": "券商页面收益率百分数，最多2位小数，不带百分号", "maxLength": 24}, "收益率", "%", "user", "券商页面显示的收益率是多少？例如6.26。")
		p["currency"] = mcpField(mcpEnum("CNY", "HKD", "USD"), "汇总币种", "ISO 4217", "ledger", "使用账户币种或证券币种；汇总金额用它计价。")
		p["holding_days"] = mcpField(mcpSchema{"type": "integer", "minimum": 0, "description": "券商页面持仓天数，可选"}, "持仓天数", "天", "user", "券商页面显示的持仓天数是多少？")
		p["new_stock"] = mcpField(mcpSchema{"type": "boolean", "description": "新股中签/新股入账的轮次；收益率以中签缴款金额为成本"}, "新股", "", "user", "这一轮是否来自新股中签入账？")
		flow := mcpObject(mcpSchema{
			"kind":     mcpField(mcpEnum("buy", "sell", "dividend", "tax"), "流水类型", "", "user", "这笔流水是买入、卖出、股息入账还是红利税？"),
			"date":     mcpDate("流水实际发生日期"),
			"price":    mcpFinancial("6", false, "成交价或每股股息，证券币种，最多6位小数；红利税填0", "价格", "证券币种", "这笔流水的成交价或每股股息是多少？红利税填0。"),
			"quantity": mcpFinancial("6", false, "成交股数；股息入账和红利税填0，最多6位小数", "数量", "股", "这笔流水成交了多少股？股息入账和红利税填0。"),
			"fee":      mcpFinancial("2", false, "这笔流水的交易费用，账户币种，最多2位小数", "费用", "账户币种", "这笔流水的交易费用是多少？"),
			"amount":   mcpFinancial("2", false, "这笔流水的发生金额，账户币种，最多2位小数", "发生金额", "账户币种", "这笔流水的发生金额是多少？"),
			"fx":       mcpField(mcpNumber("8"), "结算汇率", "账户币种/证券币种", "user", "如果这笔流水跨币种，实际结算汇率是多少？"),
			"note":     mcpField(mcpString("可选流水备注，最多500字节", 500), "流水备注", "", "optional", ""),
		}, "kind", "date", "price", "quantity", "fee", "amount")
		p["flows"] = mcpField(mcpSchema{"type": "array", "minItems": 1, "maxItems": 1000, "items": flow, "description": "券商流水明细，按券商页面逐笔记录；缺失行不要补造"}, "流水明细", "", "user", "请提供这一轮的逐笔流水；没有逐笔数据时至少提供汇总。")
		p["source"] = mcpField(mcpString("来源说明，最多200字节", 200), "来源", "", "optional", "")
		p["note"] = mcpField(mcpString("可选备注，最多2000字节", 2000), "备注", "", "optional", "")
		return mcpObject(p, append(required, "instrument", "opened_on", "closed_on", "quantity", "income", "expense", "fees", "profit", "profit_rate", "currency", "flows")...)
	case "ledger_set_cash_balance":
		p["observed_date"] = mcpField(mcpDate("当前实际现金的北京时间日期，首次提交必须为当前业务日"), "余额观测日", "Asia/Shanghai", "user", "请确认当前业务日的实际余额，不能把过去余额当作当前余额。")
		p["amount"] = mcpFinancial("2", false, "未分渠道时的现金余额，账户币种，非负，最多2位小数", "现金余额", "账户币种", "当前现金余额是多少？")
		p["currency"] = mcpField(mcpEnum("CNY", "HKD", "USD"), "账户币种", "ISO 4217", "ledger", "调用ledger_list_accounts确认账户币种。")
		row := mcpObject(mcpSchema{"channel": mcpValueProperties(false)["channel"], "currency": mcpField(mcpEnum("CNY", "HKD", "USD"), "现金币种", "ISO 4217", "user", "这个渠道的现金余额是什么币种？"), "amount": mcpFinancial("2", false, "券商现金余额原币金额；非负，最多2位小数", "现金余额", "原币", "该渠道这个币种的现金余额是多少？")}, "channel", "currency", "amount")
		p["balances"] = mcpField(mcpSchema{"type": "array", "minItems": 1, "maxItems": maxCashBalances, "items": row, "description": "按渠道和币种更新，一次原子保存；未提交的渠道和币种保留。首次分渠道取代旧的单一余额。"}, "分渠道现金余额", "原币", "user", "请提供各券商渠道、币种和当前现金余额。")
		p["hk_local_channels"] = mcpField(mcpSchema{"type": "array", "minItems": 1, "maxItems": maxCashBalances, "uniqueItems": true, "items": mcpString("香港本地证券渠道名", 128), "description": "仅将明确确认的香港本地渠道设为港币结算，须同时提交同名 HKD 余额。新增式保存，不覆盖现有渠道。港股通或仅有 B 股港币余额的渠道不填。"}, "香港本地证券渠道", "", "user", "哪些渠道通过香港本地券商交易港股并收付港元？")
		schema := mcpObject(p, append(required, "observed_date")...)
		schema["dependentRequired"] = map[string][]string{"amount": {"currency"}, "currency": {"amount"}}
		schema["anyOf"] = []any{mcpSchema{"required": []string{"balances"}, "not": mcpSchema{"anyOf": []any{mcpSchema{"required": []string{"amount"}}, mcpSchema{"required": []string{"currency"}}}}}, mcpSchema{"required": []string{"amount", "currency"}, "not": mcpSchema{"required": []string{"balances"}}}}
		return schema
	case "ledger_set_opening_positions":
		positions := mcpObject(mcpSchema{
			"instrument": mcpInstrumentSchema(),
			"quantity":   mcpFinancial("6", true, "期初持有股数，正数，最多6位小数；只记数量，不含成本", "期初股数", "股", "这只证券目前实际持有多少股？"),
			"channel":    mcpField(mcpString("券商账户（渠道）名称，最多128字节；同一证券可以在不同渠道分别出现一次", 128), "券商渠道", "", "user", "这批股数属于哪个券商账户？"),
		}, "instrument", "quantity")
		positions["x-ledger-max-items"] = maxStockOpenings
		p["positions"] = mcpField(mcpSchema{"type": "array", "minItems": 1, "maxItems": maxStockOpenings, "items": positions,
			"description": "期初持仓清单，整体替换现有期初持仓；同一证券只能出现一次"}, "期初持仓", "", "user", "账户当前实际持有哪些证券、各多少股？只需要股数，成本可以以后再补。")
		return mcpObject(p, append(required, "positions")...)
	case "ledger_edit_entry":
		p["entry_id"] = mcpField(mcpID("ledger_get_stock_book取得的准确流水ID"), "流水ID", "", "ledger", "调用ledger_get_stock_book定位准确流水，不能直接按最近一笔猜选。")
		p["action"] = mcpField(mcpEnum("replace", "void", setNoteAction), "修改操作", "", "user", "只改备注用set_note，完整更正用replace，作废用void。")
		p["note"] = mcpField(mcpString("set_note的新备注；显式空字符串表示清空，最多2000字节", 2000), "新备注", "", "user", "这条流水的备注要改成什么？")
		p["reason"] = mcpField(mcpString("更正或作废原因，非空，最多512字节", 512), "修改原因", "", "user", "更正或作废这笔记录的原因是什么？")
		p["reason"].(mcpSchema)["minLength"] = 1
		p["reason"].(mcpSchema)["x-ledger-nonblank"] = true
		trade, div := mcpValueProperties(false), mcpValueProperties(true)
		trade["kind"] = mcpField(mcpEnum("buy", "sell"), "交易类型", "", "user", "更正后的交易是买入还是卖出？")
		div["kind"] = mcpField(mcpEnum("dividend"), "分红类型", "", "ledger", "从原流水确认是否为分红；不能将买卖转换成分红。")
		div["dividend_quantity"] = mcpField(mcpFinancial("6", true, "本账户分红股数；仅用于更正历史手工金额时同步数量字段", "本账户股数", "股", "这次分红对应本账户多少股？"), "本账户股数", "股", "user", "这次分红对应本账户多少股？")
		p["replacement"] = mcpField(mcpSchema{"type": "object", "x-ledger-discriminator": "kind", "oneOf": []any{
			mcpObject(trade, "kind", "date", "quantity", "price", "fee", "currency"),
			mcpObject(div, "kind", "date", "amount", "currency"),
		}}, "完整替换数据", "", "user", "请提供与原记录业务类型一致的完整更正内容；缺失金融字段不能沿用或猜填。")
		schema := mcpObject(p, append(required, "entry_id", "action", "reason")...)
		schema["x-ledger-discriminator"] = "action"
		schema["oneOf"] = []any{
			mcpSchema{"properties": mcpSchema{"action": mcpSchema{"const": "replace"}}, "required": []string{"replacement"}, "not": mcpSchema{"required": []string{"note"}}},
			mcpSchema{"properties": mcpSchema{"action": mcpSchema{"const": "void"}, "note": mcpSchema{"not": mcpSchema{}}}, "not": mcpSchema{"required": []string{"replacement"}}},
			mcpSchema{"properties": mcpSchema{"action": mcpSchema{"const": setNoteAction}}, "required": []string{"note"}, "not": mcpSchema{"required": []string{"replacement"}}},
		}
		return schema
	}
	return nil
}

type MCPContractQuery struct {
	ToolName        string                 `json:"tool_name"`
	AccountID       string                 `json:"account_id,omitempty"`
	Instrument      *MCPInstrumentSelector `json:"instrument,omitempty"`
	EntryID         string                 `json:"entry_id,omitempty"`
	RecordID        string                 `json:"record_id,omitempty"`
	Date            string                 `json:"date,omitempty"`
	Mode            string                 `json:"mode,omitempty"`
	Action          string                 `json:"action,omitempty"`
	ReplacementKind string                 `json:"replacement_kind,omitempty"`
}

func mcpContractQuerySchema() mcpSchema {
	return mcpObject(mcpSchema{
		"tool_name":  mcpEnum("ledger_record_trade", "ledger_record_dividend", "ledger_edit_entry", "ledger_set_cash_balance", "ledger_set_opening_positions", "ledger_record_dividend_tax", "ledger_record_closed", flowCreateTool, flowEditTool, brokerAccountTool, brokerChannelTool, currencyTool, assetWriteTool, repairApplyTool),
		"record_id":  mcpID("要更正的账户资金流水ID"),
		"account_id": mcpID("可选准确账户ID，用于解释当前上下文；不提供则显示尚未确定的规则"),
		"instrument": mcpInstrumentSchema(), "entry_id": mcpID("更正或作废的原流水ID"),
		"date": mcpDate("拟记账日期，用于判断该交易是否已包含在现金余额中"), "mode": mcpEnum("trade", "complete_opening"),
		"action": mcpEnum("replace", "void", setNoteAction), "replacement_kind": mcpEnum("buy", "sell", "dividend", "tax"),
	}, "tool_name")
}

type MCPContractField struct {
	Path        string   `json:"path"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	When        string   `json:"when,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	ValueSource string   `json:"value_source,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	MaxLength   int      `json:"max_length,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Question    string   `json:"question,omitempty"`
}

type MCPConditionalRequirement struct {
	Field  string `json:"field"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type MCPWriteContract struct {
	ToolName                string                      `json:"tool_name"`
	ContractVersion         string                      `json:"contract_version"`
	BusinessDate            string                      `json:"business_date"`
	Timezone                string                      `json:"timezone"`
	InputSchema             mcpSchema                   `json:"input_schema"`
	Fields                  []MCPContractField          `json:"fields"`
	ConditionalRequirements []MCPConditionalRequirement `json:"conditional_requirements"`
	KnownContext            map[string]any              `json:"known_context"`
	UnresolvedContext       []string                    `json:"unresolved_context"`
	Examples                []map[string]any            `json:"examples"`
}

func mcpSchemaText(schema mcpSchema, key string) string {
	s, _ := schema[key].(string)
	return s
}

func mcpContractFields(schema mcpSchema, prefix, when string) []MCPContractField {
	fields := []MCPContractField{}
	properties, _ := schema["properties"].(mcpSchema)
	required, _ := schema["required"].([]string)
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		p := properties[key].(mcpSchema)
		path := prefix + key
		// Branch discriminators with only const are already described by the parent.
		if p["type"] == nil {
			continue
		}
		field := MCPContractField{Path: path, Label: mcpSchemaText(p, "x-ledger-label"), Description: mcpSchemaText(p, "description"), Type: mcpSchemaText(p, "type"), Required: slices.Contains(required, key), When: when,
			Unit: mcpSchemaText(p, "x-ledger-unit"), ValueSource: mcpSchemaText(p, "x-ledger-source"), Pattern: mcpSchemaText(p, "pattern"), Question: mcpSchemaText(p, "x-ledger-question")}
		field.Enum, _ = p["enum"].([]string)
		field.MaxLength, _ = p["maxLength"].(int)
		fields = append(fields, field)
		fields = append(fields, mcpContractFields(p, path+".", when)...)
	}
	branches, _ := schema["oneOf"].([]any)
	for _, value := range branches {
		branch := value.(mcpSchema)
		discriminator := mcpSchemaText(schema, "x-ledger-discriminator")
		condition := when
		if props, ok := branch["properties"].(mcpSchema); ok {
			if prop, ok := props[discriminator].(mcpSchema); ok {
				values, _ := prop["enum"].([]string)
				if constant, ok := prop["const"].(string); ok {
					values = []string{constant}
				}
				if condition != "" {
					condition += "; "
				}
				condition += prefix + discriminator + "=" + strings.Join(values, "|")
			}
		}
		fields = append(fields, mcpContractFields(branch, prefix, condition)...)
	}
	return fields
}

func (q MCPContractQuery) valid() bool {
	if q.RecordID != "" && (q.ToolName != flowEditTool || !validID(q.RecordID) || q.AccountID == "") {
		return false
	}
	if mcpWriteSchema(q.ToolName) == nil || q.AccountID != "" && !validID(q.AccountID) || q.Date != "" && !validDate(q.Date) || q.Instrument != nil && !q.Instrument.valid() {
		return false
	}
	switch q.ToolName {
	case brokerAccountTool:
		return q == (MCPContractQuery{ToolName: brokerAccountTool})
	case flowEditTool:
		return q.Instrument == nil && q.EntryID == "" && q.Mode == "" && q.ReplacementKind == "" && slices.Contains([]string{"", "replace", "void", setNoteAction}, q.Action)
	case flowCreateTool, assetWriteTool:
		return q.Instrument == nil && q.EntryID == "" && q.Mode == "" && q.Action == "" && q.ReplacementKind == ""
	case "ledger_record_trade":
		return q.EntryID == "" && q.Action == "" && q.ReplacementKind == "" && (q.Mode == "" || q.Mode == "trade" || q.Mode == "complete_opening")
	case "ledger_record_dividend", "ledger_record_dividend_tax", "ledger_record_closed":
		return q.EntryID == "" && q.Mode == "" && q.Action == "" && q.ReplacementKind == ""
	case "ledger_set_cash_balance", brokerChannelTool, currencyTool, repairApplyTool:
		return q.Instrument == nil && q.EntryID == "" && q.Date == "" && q.Mode == "" && q.Action == "" && q.ReplacementKind == ""
	case "ledger_set_opening_positions":
		return q.Instrument == nil && q.EntryID == "" && q.Date == "" && q.Mode == "" && q.Action == "" && q.ReplacementKind == ""
	case "ledger_edit_entry":
		return q.Instrument == nil && q.Mode == "" && (q.EntryID == "" || validID(q.EntryID)) && slices.Contains([]string{"", "replace", "void", setNoteAction}, q.Action) &&
			(q.ReplacementKind == "" || slices.Contains([]string{"buy", "sell", "dividend"}, q.ReplacementKind)) && ((q.Action != "void" && q.Action != setNoteAction) || q.Date == "" && q.ReplacementKind == "")
	}
	return false
}

func (s MCPService) WriteContract(ctx context.Context, q MCPContractQuery) (MCPWriteContract, error) {
	out := MCPWriteContract{ToolName: q.ToolName, ContractVersion: mcpContractVersion, Timezone: "Asia/Shanghai", KnownContext: map[string]any{}, UnresolvedContext: []string{}, ConditionalRequirements: []MCPConditionalRequirement{}}
	if !q.valid() {
		return out, mcpIssue("invalid_input", "请提供该写工具相关且格式合法的上下文字段", "fix_input", "tool_name", "account_id", "instrument", "entry_id", "date", "mode", "action", "replacement_kind")
	}
	out.InputSchema = mcpWriteSchema(q.ToolName)
	out.Fields = mcpContractFields(out.InputSchema, "", "")
	out.Examples = []map[string]any{mcpContractExample(q)}
	var err error
	out.BusinessDate, _, err = s.Store.cutoff()
	if err != nil {
		return out, err
	}
	var st stockState
	if q.ToolName == brokerAccountTool {
		return out, nil
	}
	if q.ToolName == flowCreateTool || q.ToolName == flowEditTool || q.ToolName == assetWriteTool {
		if q.AccountID == "" {
			out.UnresolvedContext = append(out.UnresolvedContext, "account_id")
		} else {
			err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
				a, e := readAccountInfo(ctx, tx, q.AccountID)
				if e != nil {
					return e
				}
				out.KnownContext["account"] = mcpAccount(a)
				if q.RecordID != "" {
					r, e := scanAccountRecord(tx.QueryRowContext(ctx, accountRecordSelect+` WHERE account_id=? AND id=? AND kind='cash_flow'`, q.AccountID, q.RecordID))
					if errors.Is(e, ErrNotFound) {
						return mcpIssue("record_not_found", "账户中不存在该资金流水", "select_existing", "record_id")
					}
					if e != nil {
						return e
					}
					if r.Voided {
						return ErrVoided
					}
					out.KnownContext["record"], out.KnownContext["expected_version"] = r, r.Version
				}
				return nil
			})
			if err != nil {
				return out, err
			}
		}
		if q.ToolName == flowEditTool {
			if q.RecordID == "" {
				out.UnresolvedContext = append(out.UnresolvedContext, "record_id")
			}
			out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"amount", "conditional", "修改金额或方向时两者都必须提供；其余字段省略时保持原值"})
			switch q.Action {
			case setNoteAction:
				out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"note", "required", "只改这行文字；金额、日期、币种和已附的估值保持原样"})
				out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"post_flow_assets", "forbidden", "set_note只改备注，不能同时改估值"})
			case "void":
				out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"post_flow_assets", "forbidden", "作废时不能改估值"})
			default:
				out.ConditionalRequirements = append(out.ConditionalRequirements,
					MCPConditionalRequirement{"post_flow_assets", "conditional", "独立修改本笔流水后总资产，提供amount、原记录currency及scope，不与资金流或备注编辑混用"},
					MCPConditionalRequirement{"post_flow_assets.expected_amount", "conditional", "首次补空值时省略；更正已有估值须显式用replace并匹配原总资产及该行版本。有渠道资产明细的记录不能单改合计。"})
			}
		}
		return out, nil
	}
	var identity *Instrument
	var previous *StockEntry
	if q.AccountID == "" {
		out.UnresolvedContext = append(out.UnresolvedContext, "account_id")
	} else {
		err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
			var err error
			st, err = readStockState(ctx, tx, q.AccountID)
			if err != nil {
				return err
			}
			out.KnownContext["account"], out.KnownContext["version"], out.KnownContext["cash_anchor"] = mcpAccount(st.account), st.version(), st.journal.Cash
			if len(st.journal.HKLocalChannels) > 0 {
				out.KnownContext["hk_local_channels"] = st.journal.HKLocalChannels
			}
			if st.current.Snapshot != nil && len(st.current.Snapshot.CashBalances) > 0 {
				out.KnownContext["cash_balances"] = st.current.Snapshot.CashBalances
			}
			if q.EntryID != "" {
				for _, e := range st.entries {
					if e.ID == q.EntryID {
						copy := e
						previous = &copy
						i := st.instruments[e.InstrumentID]
						identity = &i
					}
				}
				if previous == nil {
					return mcpIssue("entry_not_found", "账户中不存在该流水", "select_existing", "entry_id")
				}
				if previous.Voided {
					return ErrVoided
				}
				out.KnownContext["entry"] = previous
			}
			if q.Instrument != nil {
				for _, i := range st.instruments {
					if i.Market == q.Instrument.Market && i.Code == q.Instrument.Code {
						if identity != nil {
							return ErrCorrupt
						}
						copy := i
						identity = &copy
					}
				}
				if identity == nil {
					var i Instrument
					err := tx.QueryRowContext(ctx, `SELECT id,market,code,name,currency FROM instruments WHERE market=? AND code=? ORDER BY id LIMIT 1`, q.Instrument.Market, q.Instrument.Code).Scan(&i.ID, &i.Market, &i.Code, &i.Name, &i.Currency)
					if err != nil && !errors.Is(err, sql.ErrNoRows) {
						return err
					}
					if err == nil {
						identity = &i
					}
				}
			}
			if identity != nil {
				if _, code := quoteSymbol(*identity); code != "" || !validID(identity.ID) || !validText(identity.Name) {
					return ErrCorrupt
				}
				out.KnownContext["instrument"] = instrumentJSON{identity.ID, identity.Market, identity.Code, identity.Name, identity.Currency}
			}
			return nil
		})
		if err != nil {
			return out, err
		}
	}
	if q.ToolName == "ledger_set_cash_balance" {
		out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"observed_date", "required", "首次提交必须为当前北京时间业务日；已提交重试先恢复原回执"})
		return out, nil
	}
	if q.ToolName == brokerChannelTool || q.ToolName == currencyTool || q.ToolName == repairApplyTool {
		if q.ToolName == currencyTool && q.AccountID != "" {
			out.KnownContext["expected_version"] = strconv.FormatInt(st.account.Version, 10)
		}
		if q.ToolName == brokerChannelTool && q.AccountID != "" {
			out.KnownContext["default_channel"] = st.journal.DefaultChannel
		}
		return out, nil
	}
	if q.ToolName == "ledger_set_opening_positions" {
		out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"positions", "required", "整体替换期初持仓清单；只记股数，成本、费用与结算汇率保持未知"})
		return out, nil
	}
	fxPath := "fx"
	if q.ToolName == "ledger_edit_entry" {
		fxPath = "replacement.fx"
		status, reason := "undetermined", "完整更正用replace并提供replacement；只改备注用set_note并提供note；作废用void"
		switch q.Action {
		case "replace":
			status, reason = "required", "完整更正，必需金融字段不能省略"
		case "void":
			status, reason = "forbidden", "作废操作禁止replacement"
		case setNoteAction:
			status, reason = "forbidden", "只改原流水备注，不重填成交或结算数据"
			out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"note", "required", "显式提供新备注，清空请传空字符串"})
		default:
			out.UnresolvedContext = append(out.UnresolvedContext, "action")
		}
		out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{"replacement", status, reason})
		if previous == nil {
			out.UnresolvedContext = append(out.UnresolvedContext, "entry_id")
		} else if q.ReplacementKind != "" && (q.ReplacementKind == "dividend") != (previous.Kind == "dividend") {
			return out, mcpInvalid("replacement_kind")
		}
		if q.Action == "void" || q.Action == setNoteAction {
			return out, nil
		}
	}
	status, reason := "undetermined", "上下文不足；跨币种需要结算时必填，历史覆盖等分支需读取账户及原流水；写入时重新校验"
	if identity == nil {
		out.UnresolvedContext = append(out.UnresolvedContext, "instrument")
	}
	if q.AccountID != "" && identity != nil && (q.ToolName != "ledger_edit_entry" || q.Action == "replace") {
		channel := st.journal.DefaultChannel
		if previous != nil {
			channel = previous.Channel
		}
		target := st.channelSettlement(*identity, channel, previous)
		if identity.Market == "HK" && previous == nil && len(st.journal.HKLocalChannels) > 0 && st.settlementTarget(nil) != HKD {
			out.KnownContext["default_settlement_currency"] = st.settlementTarget(nil)
			out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{fxPath, "conditional", "hk_local_channels 中的香港本地券商以港元收付，汇率固定为 1。其余港股通渠道按实际结算汇率记账。"})
			return out, nil
		}
		out.KnownContext["settlement_currency"] = target
		if identity.Currency == target {
			status, reason = "optional", "同币种确定使用1；显式提供非1值将拒绝"
		} else if q.Date == "" {
			out.UnresolvedContext = append(out.UnresolvedContext, "date")
		} else {
			required, why := mcpNeedsFX(st, *identity, channel, q.Date, q.Mode == "complete_opening", previous)
			status, reason = "optional", why
			if required {
				status = "required"
			}
		}
	}
	out.ConditionalRequirements = append(out.ConditionalRequirements, MCPConditionalRequirement{fxPath, status, reason})
	return out, nil
}

// Shared by contract discovery and the transactional write check. No prices or
// exchange rates are fetched here, and this explanation never authorizes a write.
func mcpNeedsFX(st stockState, instrument Instrument, channel, date string, opening bool, previous *StockEntry) (bool, string) {
	if instrument.Currency == st.channelSettlement(instrument, channel, previous) {
		return false, "同币种确定使用1"
	}
	if len(st.journal.CashBalances) > 0 && nativeBShare(instrument) {
		return false, "B股按证券原币结算，更新同渠道的原币现金余额"
	}
	if previous != nil && previous.Event != nil {
		return true, "跨币种自动分红更正需要实际汇率"
	}
	if st.journal.Cash == nil && len(st.journal.CashBalances) == 0 {
		return false, "未设置现金余额；保存原币事实，不把未知汇率当作已结算汇率"
	}
	if opening || previous != nil && previous.Opening {
		return false, "初始买入已包含在现金余额中"
	}
	a := st.journal.Cash
	if a == nil {
		p := st.journal.earliestCash()
		for _, row := range st.journal.CashBalances {
			if row.Channel == channel && row.Currency == st.settlementTarget(previous) {
				p = row
				break
			}
		}
		a = &CashAnchor{Date: p.Date, Sequence: p.Sequence}
	}
	if date < a.Date || date == a.Date && previous != nil && previous.Sequence <= a.Sequence {
		return false, "这笔历史流水已包含在现金余额中"
	}
	return true, "跨币种且需要现金结算，必须提供实际汇率，方向为每1单位证券币种对应多少账户币种"
}

func mcpContractExample(q MCPContractQuery) map[string]any {
	in := map[string]any{"request_id": "message-demo-001", "account_id": "account-demo", "expected_version": "0"}
	trade := map[string]any{"kind": "buy", "date": "2026-09-06", "quantity": "100", "price": "10", "fee": "0", "currency": "CNY"}
	switch q.ToolName {
	case brokerAccountTool:
		return map[string]any{"request_id": "example-new-book-1", "name": "合成账本", "currency": "CNY", "opening_date": "2026-01-01"}
	case brokerChannelTool:
		in["channel"], in["reason"] = "示例券商", "已确认只有一个券商渠道"
	case currencyTool:
		in["currency"], in["reason"], in["expected_version"] = "HKD", "统一到账户实际结算币种", "1"
	case assetWriteTool:
		delete(in, "expected_version")
		in["date"], in["currency"], in["amount"], in["scope"] = "2026-09-06", "CNY", "1234.56", "positions_only"
	case repairApplyTool:
		in["expected_version"], in["switch_request_id"], in["plan_digest"], in["reason"] = "2", "previous-switch", receiptDigest("synthetic-preview"), "按原审计恢复"
	case flowCreateTool:
		delete(in, "expected_version")
		in["direction"], in["date"], in["amount"], in["currency"] = "out", "2026-09-06", "80.00", "CNY"
	case flowEditTool:
		in["expected_version"], in["record_id"] = "1", "manual-example"
		switch q.Action {
		case "replace":
			in["action"], in["reason"] = "replace", "按原估值日补正持仓市值"
			in["post_flow_assets"] = mcpSchema{"expected_amount": "1000.00", "amount": "1050.00", "currency": "CNY", "scope": "positions_and_cash"}
		case "void":
			in["action"], in["reason"] = "void", "经核对为重复流水"
		default:
			in["action"], in["note"], in["reason"] = setNoteAction, "已核对", "补充转账说明"
		}
	case "ledger_record_trade":
		for k, v := range trade {
			in[k] = v
		}
		delete(in, "kind")
		in["side"], in["instrument"] = "buy", MCPInstrumentSelector{"SH", "600036"}
	case "ledger_record_dividend":
		in["instrument"], in["date"], in["amount"], in["currency"] = MCPInstrumentSelector{"SH", "600036"}, "2026-09-06", "100.00", "CNY"
	case "ledger_record_dividend_tax":
		in["instrument"], in["date"], in["amount"], in["currency"], in["note"] = MCPInstrumentSelector{"SH", "600036"}, "2026-09-06", "20.00", "CNY", "股息红利税补缴"
	case "ledger_record_closed":
		in["instrument"], in["channel"] = MCPInstrumentSelector{"HK", "00700"}, "华泰满意"
		in["opened_on"], in["closed_on"] = "2024-01-02", "2024-06-03"
		in["quantity"], in["income"], in["expense"], in["fees"] = "100", "1200.00", "1000.00", "5.00"
		in["profit"], in["profit_rate"], in["currency"] = "195.00", "19.50", "CNY"
		in["flows"] = []map[string]any{
			{"kind": "buy", "date": "2024-01-02", "price": "10.00", "quantity": "100", "fee": "5.00", "amount": "1005.00", "fx": "1"},
			{"kind": "sell", "date": "2024-06-03", "price": "12.00", "quantity": "100", "fee": "5.00", "amount": "1195.00", "fx": "1"},
		}
		in["source"] = "合成示例"
	case "ledger_set_cash_balance":
		in["observed_date"], in["amount"], in["currency"] = "2026-09-06", "1000.00", "CNY"
	case "ledger_set_opening_positions":
		in["positions"] = []map[string]any{{"instrument": MCPInstrumentSelector{"SH", "600036"}, "quantity": "100"}}
	case "ledger_edit_entry":
		in["entry_id"], in["action"], in["reason"] = "entry-demo", "replace", "核对实际成交记录"
		in["replacement"] = trade
		if q.ReplacementKind == "dividend" {
			in["replacement"] = map[string]any{"kind": "dividend", "date": "2026-09-06", "amount": "100.00", "currency": "CNY"}
		}
		if q.Action == "void" {
			in["action"] = "void"
			delete(in, "replacement")
		}
		if q.Action == setNoteAction {
			in["action"], in["reason"], in["note"] = setNoteAction, "补充交易说明", "买入示例证券 100 股"
			delete(in, "replacement")
		}
	}
	return in
}
