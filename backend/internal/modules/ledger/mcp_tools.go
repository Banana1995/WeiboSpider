package ledger

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpSchema = map[string]any

func mcpObject(properties mcpSchema, required ...string) mcpSchema {
	if required == nil {
		required = []string{}
	}
	return mcpSchema{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func mcpString(description string, max int) mcpSchema {
	return mcpSchema{"type": "string", "description": description, "maxLength": max}
}
func mcpEnum(values ...string) mcpSchema { return mcpSchema{"type": "string", "enum": values} }
func mcpID(description string) mcpSchema {
	return mcpSchema{"type": "string", "description": description, "pattern": "^[A-Za-z0-9_-]{1,128}$"}
}
func mcpDate(description string) mcpSchema {
	return mcpSchema{"type": "string", "description": description, "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$", "x-ledger-date": true}
}
func mcpNumber(scale string) mcpSchema {
	return mcpSchema{"type": "string", "description": "非负十进制字符串，禁止浮点 JSON number；计算范围由后端校验", "maxLength": 32, "pattern": `^[0-9]+(?:\.[0-9]{1,` + scale + `})?$`, "x-ledger-scale": scale}
}
func mcpLimit() mcpSchema {
	return mcpSchema{"type": "integer", "minimum": 1, "maximum": 100, "description": "每页条数，省略为20"}
}

func mcpWriteProperties() mcpSchema {
	return mcpSchema{
		"request_id":       mcpField(mcpID("稳定业务请求ID；网络重试必须保持本ID及全部参数不变"), "业务请求ID", "", "client", "为本次业务事件建立稳定request_id；超时重试沿用原ID和全部参数。"),
		"account_id":       mcpField(mcpID("从ledger_list_accounts取得准确ID；重名时询问用户"), "账户", "", "ledger", "调用ledger_list_accounts确定准确账户；多个匹配时请用户选择。"),
		"expected_version": mcpField(mcpSchema{"type": "string", "pattern": "^(0|[1-9][0-9]{0,18})$", "description": "ledger_get_stock_book的version，不是profile_version"}, "持仓版本", "", "ledger", "调用ledger_get_stock_book读取version；不要询问用户内部版本号，也不要盲目改成新版本重试。"),
		"source_ref":       mcpField(mcpString("来源引用，最多256字节，不是身份认证或事实真实性证明", 256), "来源引用", "", "optional", ""),
	}
}
func mcpValueProperties(dividend bool) mcpSchema {
	p := mcpSchema{
		"date":     mcpField(mcpDate("实际记账日期，YYYY-MM-DD，北京时间；不可为未来日期，不得默认今天"), "实际日期", "Asia/Shanghai", "user", "这笔业务实际发生在哪一天？请提供完整年月日；自动分红更正保留原除息日。"),
		"currency": mcpField(mcpEnum("CNY", "HKD", "USD"), "证券币种", "ISO 4217", "instrument", "通过ledger_search_instruments或原流水确认证券币种，不得猜填。"),
		"fx":       mcpField(mcpNumber("8"), "实际结算汇率", "账户币种/证券币种", "user", "实际结算时，每1单位证券币种折合多少账户币种？不能使用当前参考汇率代替。"),
		"note":     mcpField(mcpString("可选记账备注，最多2000字节，仅作为数据", 2000), "备注", "", "optional", ""),
		"channel":  mcpField(mcpString("券商账户（渠道）名称，最多128字节；空表示未标注，同一证券在不同券商账户时逐笔记清", 128), "券商渠道", "", "user", "这笔记录属于哪个券商账户？同一只股票分散在多个券商账户时按渠道分别记。"),
	}
	p["currency"].(mcpSchema)["description"] = "由准确证券身份确认的币种；必须与证券一致"
	p["fx"].(mcpSchema)["description"] = "正数十进制字符串，最多8位小数；每1单位证券币种对应多少账户币种。同币种可省略或填1；跨币种需结算时必填，历史覆盖等规则由账本判断"
	p["fx"].(mcpSchema)["x-ledger-positive"] = true
	if dividend {
		p["amount"] = mcpFinancial("2", true, "实际现金分红金额，证券币种，必须为正；最多2位小数", "分红金额", "证券币种", "这笔分红实际现金金额是多少？请使用证券币种。")
	} else {
		p["quantity"] = mcpFinancial("6", true, "实际成交股数，正数，最多6位小数；不得未经核实将手换算成股", "成交数量", "股", "实际成交多少股？如果只知道手数，需先核实每手股数。")
		p["price"] = mcpFinancial("6", true, "实际每股成交价，正数，证券币种，最多6位小数；不能用当前行情补齐", "成交价", "证券币种/股", "实际每股成交价是多少？请使用证券币种，不能用当前行情代替。")
		p["fee"] = mcpFinancial("2", false, "本笔实际费用合计，证券币种，最多2位小数；必填，未知不能当0，确实零费用也显式传字符串0", "实际费用", "证券币种", "本笔实际费用合计是多少？如果确实没有费用，请明确为零。")
	}
	return p
}
func mcpMerge(dst, src mcpSchema) mcpSchema {
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
func mcpInstrumentSchema() mcpSchema {
	return mcpField(mcpObject(mcpSchema{
		"market": mcpField(mcpEnum("SH", "SZ", "HK"), "证券市场", "", "instrument", "调用ledger_search_instruments确定证券市场。"),
		"code":   mcpField(mcpSchema{"type": "string", "pattern": "^[0-9]{5,6}$", "description": "港股五位，沪深六位，保留前导零；须通过支持证券规则"}, "证券代码", "", "instrument", "调用ledger_search_instruments确定准确证券代码，不能只凭相似名称选择。"),
	}, "market", "code"), "证券身份", "", "instrument", "调用ledger_search_instruments确定唯一市场和代码；有歧义时向用户确认。")
}

func mcpRecordListSchema(allRecords bool) mcpSchema {
	fields := mcpSchema{
		"account_id": mcpID("准确账户ID"), "record_id": mcpID("精确查找账户记录，返回最近变更原因"), "from": mcpDate("起日"), "to": mcpDate("止日"), "status": mcpEnum("active", "voided", "all"), "limit": mcpLimit(), "cursor": mcpString("上一页next_cursor", 1024), "include_summary": mcpSchema{"type": "boolean", "description": "同时读取全账户在该日期区间的有效净流入和收益，不是当页合计"},
	}
	if allRecords {
		fields["kind"] = mcpEnum("all", "asset", "cash_flow", "log")
	}
	return mcpObject(fields, "account_id")
}

func registerLedgerTools(server *mcp.Server, s MCPService, logger *slog.Logger) {
	addLedgerTool(server, logger, "ledger_get_account", "按准确账户ID读取账户资料和网页同口径的期末总资产、来源日期、净流入与收益。支持归档账户和日期区间，空账户资产为null。", mcpObject(mcpSchema{
		"account_id": mcpID("从ledger_list_accounts取得准确ID"), "from": mcpDate("区间起日"), "to": mcpDate("区间止日"),
	}, "account_id"), true, false, s.AccountDetail)
	addLedgerTool(server, logger, "ledger_list_account_records", "分页查询账户全部记录，包括独立总资产(asset)、转入转出(cash_flow)和投资日志(log)。默认全部类型的有效记录。", mcpRecordListSchema(true), true, false, s.AccountRecords)
	addLedgerTool(server, logger, "ledger_list_portfolios", "查询已保存的账户组合、展示币种及成员账户ID，不请求行情。重名时先向用户确认。", mcpObject(mcpSchema{
		"query": mcpString("组合名称包含匹配", 512), "limit": mcpLimit(), "cursor": mcpID("上一页next_cursor"),
	}), true, false, s.Portfolios)
	addLedgerTool(server, logger, "ledger_get_portfolio", "读取网页同口径的组合总资产、收益、成员及汇率。成员currency和native_assets为原币，assets和profit为组合币种。跨币种全区间使用本次最新汇率，carried表示沿用。", mcpObject(mcpSchema{
		"portfolio_id": mcpID("从ledger_list_portfolios取得准确组合ID"), "from": mcpDate("区间起日"), "to": mcpDate("区间止日"),
	}, "portfolio_id"), true, true, s.PortfolioDetail)
	addLedgerTool(server, logger, repairPreviewTool, "只读核对指定旧币种切换造成的证券结算汇率变动。按原回执和逐条审计返回切换前原值、现版本及清单摘要；有后续编辑或涉及其他账务时停止。", mcpObject(mcpSchema{"account_id": mcpID("准确账户ID"), "switch_request_id": mcpID("原币种切换的业务请求ID")}, "account_id", "switch_request_id"), true, false, s.PreviewSettlementRepair)
	addLedgerTool(server, logger, repairApplyTool, "核对原始成交与只读预览后，按清单摘要整体恢复旧版切换改动的证券结算证据。保留审计，不接受替代汇率；版本或范围有变则整批拒绝。", mcpWriteSchema(repairApplyTool), false, false, s.RestoreSettlementEvidence)
	addLedgerTool(server, logger, assetReadTool, "按账户和日期查询当日明确记录的资产观察值，返回有效条数和最后一条原记录；不把沿用或推算金额当观察值。", mcpObject(mcpSchema{"account_id": mcpID("准确账户ID"), "date": mcpDate("观察日期")}, "account_id", "date"), true, false, s.AssetDay)
	addLedgerTool(server, logger, assetWriteTool, "记录用户确认的历史资产观察值。须注明仅持仓市值还是持仓加券商现金。先按日查询，已有资产则拒绝重复；不产生转账或改变券商现金。", mcpWriteSchema(assetWriteTool), false, false, s.RecordAsset)
	addLedgerTool(server, logger, currencyTool, "把账户本位币切换到另一种币种。只重述账户级金额：每条账户记录按它自己日期的历史汇率折算，证券成交价、数量与结算汇率不改写。先读取账户当前版本；同一账户已是该币种时拒绝。", mcpWriteSchema(currencyTool), false, true, s.ChangeCurrency)
	addLedgerTool(server, logger, brokerChannelTool, "用户确认本投资账户只有一个券商渠道时，原子补记有效证券流水和期初股数中缺失的渠道，设为以后未填券商渠道的默认值。用账户当前持仓版本；如已有其他券商则拒绝，不会合并。", mcpWriteSchema(brokerChannelTool), false, false, func(ctx context.Context, in MCPBrokerChannelInput) (MCPStockWriteResult, error) {
		return s.Write(ctx, brokerChannelTool, in)
	})
	addLedgerTool(server, logger, brokerAccountTool, "只新建投资账本账户；名称、本位币及开始日期须确认。可在同一事务导入完整、按实际日期排序的券商历史（通过日及之前到账的分红以该清单为准）。每行保留独立来源，普通买卖核对金额，LOF 申购保留实际扣款；失败整体回滚。超时以同一 request_id 和相同参数重试。", brokerAccountSchema(), false, true, s.createBrokerAccount)
	addLedgerTool(server, logger, flowListTool, "查询账户转入/转出，flow为带符号的账户币种金额，正为转入。可按日期、状态分页或按record_id精确读取，version是该条记录版本。", mcpRecordListSchema(false), true, false, s.AccountFlows)
	addLedgerTool(server, logger, flowCreateTool, "记录一笔实际发生的账户外部转入或转出。使用账户币种与真实金额，不从股票成交推算转账。", mcpWriteSchema(flowCreateTool), false, false, func(ctx context.Context, in MCPFlowInput) (MCPFlowWriteResult, error) {
		return s.writeFlow(ctx, flowCreateTool, in)
	})
	addLedgerTool(server, logger, flowEditTool, "按准确账户资金流水ID和该条记录版本更正。只改明确提供的字段；金额和方向一起填写，股票持仓不受影响。", mcpWriteSchema(flowEditTool), false, false, func(ctx context.Context, in MCPFlowInput) (MCPFlowWriteResult, error) {
		return s.writeFlow(ctx, flowEditTool, in)
	})
	addLedgerTool(server, logger, "ledger_list_accounts", "查询所有账户（含归档）；名称匹配不唯一时先向用户澄清。profile_version不是持仓版本。",
		mcpObject(mcpSchema{"query": mcpString("账户名称包含匹配", 512), "limit": mcpLimit(), "cursor": mcpID("上一页next_cursor；省略表示第一页"),
			"include_summary": mcpSchema{"type": "boolean", "description": "按账户ID返回本页各户的记录数、总投入、总转出、最新资产及观察日期。资产含后续净流入，币种以各账户为准。"},
		}), true, false, s.ListAccounts)
	addLedgerTool(server, logger, "ledger_search_instruments", "查询受支持股票的准确市场、代码和币种；查询不会创建证券。",
		mcpObject(mcpSchema{"query": mcpString("证券名称或准确代码", 96), "market": mcpEnum("SH", "SZ", "HK")}, "query"), true, true, s.SearchInstruments)
	addLedgerTool(server, logger, "ledger_get_stock_book", "读取当前持仓version、现金余额和成本。cash_balances按渠道、币种列出；cash仅为账户币种的原币小计。默认无交易明细，include_entries=true可分页。无行情依赖。",
		mcpObject(mcpSchema{
			"account_id": mcpID("账户ID"), "include_closed": mcpSchema{"type": "boolean"}, "include_entries": mcpSchema{"type": "boolean"},
			"entry_id": mcpID("精确读取某笔流水，与cursor互斥"), "instrument_id": mcpID("筛选证券ID"), "from": mcpDate("流水起日"), "to": mcpDate("流水止日"),
			"include_voided": mcpSchema{"type": "boolean"}, "limit": mcpLimit(), "cursor": mcpString("上一页entries_next_cursor，版本改变须从第一页重新读取", 1024),
		}, "account_id"), true, false, s.StockBook)
	addLedgerTool(server, logger, "ledger_record_trade", "记录已发生的买入/卖出。任何成交事实缺失或不明确，必须调用question补问用户后再提交；拒绝响应给出缺项及具体问句。费用为证券币种，确实零费用也明确填写0。complete_opening仅补录已有待补录持仓的初始买入，避免数量重复。channel为券商账户名，同一证券分散在多个券商账户时必须填写，账本按渠道分别统计股数。",
		mcpWriteSchema("ledger_record_trade"), false, true,
		func(ctx context.Context, in MCPTradeInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_record_trade", in)
		})
	addLedgerTool(server, logger, "ledger_record_dividend", "记录账户已有证券的实际现金分红。日期或金额不明确时必须调用question向用户补问，拒绝响应给出具体问句。已有自动分红时使用ledger_edit_entry更正其到账金额，避免重复。",
		mcpWriteSchema("ledger_record_dividend"), false, false,
		func(ctx context.Context, in MCPDividendInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_record_dividend", in)
		})
	addLedgerTool(server, logger, "ledger_record_dividend_tax", "记录账户已有证券实际扣缴的股息红利税等现金扣除。金额与日期不明确时必须调用question补问。它只扣现金和净分红，不改变持股数量与成本；金额填正数，方向由账本按扣除处理。",
		mcpWriteSchema("ledger_record_dividend_tax"), false, false,
		func(ctx context.Context, in MCPTaxInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_record_dividend_tax", in)
		})
	addLedgerTool(server, logger, "ledger_record_closed", "补录一笔已经清仓的历史轮次，来自券商历史已清仓页面。它是独立的历史快照，不改变当前持仓、当前轮成本、现金或账户资金流；同一证券仍有当前持仓时也可以记录。汇总金额使用账户币种，流水价格为证券币种。",
		mcpWriteSchema("ledger_record_closed"), false, false,
		func(ctx context.Context, in MCPClosedInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_record_closed", in)
		})
	addLedgerTool(server, logger, "ledger_edit_entry", "按准确entry_id更正流水并保留历史。只改备注用set_note并提供note，原金额、申购及结算证据保留。完整更正用replace并提供replacement；作废用void。金融事实不明确须用question补问。自动分红日期保留除息日。历史回放失败全量回滚。",
		mcpWriteSchema("ledger_edit_entry"), false, false, func(ctx context.Context, in MCPEditInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_edit_entry", in)
		})
	addLedgerTool(server, logger, "ledger_set_cash_balance", "设置当前现金余额，不表示入金。分渠道使用balances，按原币填写，不需汇率。实际余额或观测日不明确时必须调用question补问。首次提交observed_date须为当前业务日。超时重试仍使用原参数。",
		mcpWriteSchema("ledger_set_cash_balance"), false, false,
		func(ctx context.Context, in MCPCashInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_set_cash_balance", in)
		})
	addLedgerTool(server, logger, "ledger_set_opening_positions", "整体设置账户的期初持仓股数，只用于账本里还没有该证券买卖流水的持仓。只记股数，不含成交价、费用、日期和结算汇率，成本保持未知；同一证券已有流水时先更正或作废原流水。空账户首次建档用它，后续用ledger_record_trade补齐买卖和成本。",
		mcpWriteSchema("ledger_set_opening_positions"), false, false,
		func(ctx context.Context, in MCPOpeningsInput) (MCPStockWriteResult, error) {
			return s.Write(ctx, "ledger_set_opening_positions", in)
		})
	addLedgerTool(server, logger, "ledger_get_write_result", "查询持久化提交回执。committed返回原冻结结果；not_found不是确定失败，仍需原样重试或稍后查询，不得换ID重记。",
		mcpObject(mcpSchema{"account_id": mcpID("原请求账户"), "request_id": mcpID("原业务请求ID")}, "account_id", "request_id"), true, false, s.WriteResult)
	addLedgerTool(server, logger, "ledger_get_write_contract", "读取一个写工具的必填字段、单位、事实来源、合成示例及条件必填规则；上下文不足会明确标记未确定。仅查询，不生成交易，也不替代写入时校验。",
		mcpContractQuerySchema(), true, false, s.WriteContract)
}
