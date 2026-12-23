// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package homepage_layout

import (
	"context"
	"strings"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/integration/rpc/types/integration"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GameHomepageLayoutGetLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameHomepageLayoutGetLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameHomepageLayoutGetLogic {
	return &GameHomepageLayoutGetLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameHomepageLayoutGetLogic) GameHomepageLayoutGet(req *types.GameHomepageLayoutGetReq) (resp *types.GameHomepageLayoutResp, err error) {
	// 构建 RPC 请求（使用 code 参数）
	pbReq := &pb.GetGameHomepageLayoutByCodeRequest{
		Code: req.Code,
	}
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	l.ctx = ctxdata.WithOperatorCode(l.ctx, operatorCode)
	// 调用 RPC 服务获取首页版面数据
	pbResp, err := l.svcCtx.OperatorGameRpc.GetGameHomepageLayoutByCode(l.ctx, pbReq)
	if err != nil {
		l.Errorf("GetGameHomepageLayoutByCode failed: %v", err)
		return nil, err
	}

	// 获取客户端 IP 并查询地理位置
	clientIP := l.getClientIP()
	countryCode := ""
	countryName := ""
	if clientIP != "" && clientIP != "127.0.0.1" && !strings.HasPrefix(clientIP, "::1") {
		countryCode, countryName = l.getCountryCodeByIP(clientIP)
		if countryCode == "" && countryName != "" {
			countryCode = l.getCountryCodeByName(countryName)
		}
		l.Infof("[GameHomepageLayoutGet] 获取到客户端IP: %s, 国家代码: %s, 国家: %s", clientIP, countryCode, countryName)
	} else {
		l.Infof("[GameHomepageLayoutGet] 无法获取客户端IP或为本地IP，不进行地理位置过滤，保留所有游戏: %s", clientIP)
	}

	// 如果成功获取国家代码，过滤游戏列表
	if countryCode != "" && pbResp.Data != nil && pbResp.Data.Sections != nil {
		l.Infof("[GameHomepageLayoutGet] 按国家代码 %s 过滤游戏列表, 共 %d 个版块", countryCode, len(pbResp.Data.Sections))
		l.filterGamesByCountry(pbResp.Data.Sections, countryCode)
	}

	// 转换响应数据，包含翻译逻辑
	return GameHomepageLayoutProtoToResponse(l.ctx, pbResp.Data, countryCode, countryName), nil
}

// getClientIP 从 context 中获取客户端 IP 地址（由 ClientMeta 中间件注入）
func (l *GameHomepageLayoutGetLogic) getClientIP() string {
	return ctxdata.ClientIPFromCtx(l.ctx)
}

// getCountryCodeByIP 通过 Integration RPC 查询 IP 对应的国家代码
func (l *GameHomepageLayoutGetLogic) getCountryCodeByIP(ip string) (string, string) {
	if l.svcCtx == nil || l.svcCtx.IntegrationRpc == nil {
		l.Errorf("[getCountryCodeByIP] Integration RPC 不可用")
		return "", ""
	}

	// 调用 Integration RPC 查询 IP 信息
	resp, err := l.svcCtx.IntegrationRpc.SearchIp(l.ctx, &integration.SearchIpReq{
		Ips:  []string{ip},
		Lang: "en", // 使用英文获取国家代码
	})
	if err != nil {
		l.Errorf("[getCountryCodeByIP] 查询IP失败: ip=%s, error=%v", ip, err)
		return "", ""
	}

	if resp == nil || len(resp.List) == 0 {
		l.Errorf("[getCountryCodeByIP] 查询结果为空: ip=%s", ip)
		return "", ""
	}
	// 获取国家代码
	countryCode := resp.List[0].CountryCode
	if countryCode == "" {
		l.Errorf("[getCountryCodeByIP] 国家代码为空: ip=%s, country=%s", ip, resp.List[0].Country)
	}
	return countryCode, resp.List[0].Country
}

// filterGamesByCountry 根据国家代码过滤游戏列表
func (l *GameHomepageLayoutGetLogic) filterGamesByCountry(sections []*pb.Section, countryCode string) {
	l.Infof("[filterGamesByCountry] 开始按国家代码 %s 过滤游戏", countryCode)

	for _, section := range sections {
		if section.Games == nil || len(section.Games) == 0 {
			continue
		}

		filteredGames := []*pb.SectionGame{}
		for _, game := range section.Games {
			if l.isGameAllowedForCountry(game, countryCode) {
				filteredGames = append(filteredGames, game)
			} else {
				l.Infof("[filterGamesByCountry] 游戏 %s 因国家限制被过滤", game.GameCode)
			}
		}

		l.Infof("[filterGamesByCountry] Section %s: 过滤前 %d 个游戏，过滤后 %d 个游戏",
			section.SectionCode, len(section.Games), len(filteredGames))
		section.Games = filteredGames
	}
}

// isGameAllowedForCountry 判断游戏是否对该国家允许
// 白名单优先：如果有 AllowedCountries，只检查该列表；否则检查 BlockedCountries
func (l *GameHomepageLayoutGetLogic) isGameAllowedForCountry(game *pb.SectionGame, countryCode string) bool {
	// 情况1：有白名单（AllowedCountries），只检查白名单
	if game.AllowedCountries != nil && len(game.AllowedCountries) > 0 {
		for _, allowedCountry := range game.AllowedCountries {
			if strings.EqualFold(allowedCountry, countryCode) {
				return true
			}
		}
		l.Infof("[isGameAllowedForCountry] 游戏 %s 有白名单限制，国家 %s 不在白名单中",
			game.GameCode, countryCode)
		return false
	}

	// 情况2：没有白名单，检查黑名单（BlockedCountries）
	if game.BlockedCountries != nil && len(game.BlockedCountries) > 0 {
		for _, blockedCountry := range game.BlockedCountries {
			if strings.EqualFold(blockedCountry, countryCode) {
				l.Infof("[isGameAllowedForCountry] 游戏 %s 有黑名单限制，国家 %s 在黑名单中",
					game.GameCode, countryCode)
				return false
			}
		}
		return true
	}

	// 情况3：既没有白名单也没有黑名单，允许所有国家
	return true
}

// 根据countryName映射出对应的countryCode
func (l *GameHomepageLayoutGetLogic) getCountryCodeByName(countryName string) string {
	// 这里可以使用一个预定义的映射表，或者调用外部服务获取
	countryNameToCode := map[string]string{
		// 北美洲
		"美国":                     "US",
		"美國":                     "US",
		"United States":          "US",
		"加拿大":                    "CA",
		"Canada":                 "CA",
		"墨西哥":                    "MX",
		"Mexico":                 "MX",
		"巴西":                     "BR",
		"Brazil":                 "BR",
		"阿根廷":                    "AR",
		"Argentina":              "AR",
		"哥伦比亚":                   "CO",
		"哥倫比亞":                   "CO",
		"Colombia":               "CO",
		"智利":                     "CL",
		"Chile":                  "CL",
		"秘鲁":                     "PE",
		"秘魯":                     "PE",
		"Peru":                   "PE",
		"英国":                     "GB",
		"英國":                     "GB",
		"United Kingdom":         "GB",
		"德国":                     "DE",
		"德國":                     "DE",
		"Germany":                "DE",
		"法国":                     "FR",
		"法國":                     "FR",
		"France":                 "FR",
		"意大利":                    "IT",
		"Italy":                  "IT",
		"西班牙":                    "ES",
		"Spain":                  "ES",
		"葡萄牙":                    "PT",
		"Portugal":               "PT",
		"荷兰":                     "NL",
		"荷蘭":                     "NL",
		"Netherlands":            "NL",
		"瑞士":                     "CH",
		"Switzerland":            "CH",
		"波兰":                     "PL",
		"波蘭":                     "PL",
		"Poland":                 "PL",
		"瑞典":                     "SE",
		"Sweden":                 "SE",
		"日本":                     "JP",
		"Japan":                  "JP",
		"韩国":                     "KR",
		"韓國":                     "KR",
		"South Korea":            "KR",
		"印度":                     "IN",
		"India":                  "IN",
		"越南":                     "VN",
		"Vietnam":                "VN",
		"菲律宾":                    "PH",
		"菲律賓":                    "PH",
		"Philippines":            "PH",
		"印度尼西亚":                  "ID",
		"印度尼西亞":                  "ID",
		"Indonesia":              "ID",
		"马来西亚":                   "MY",
		"馬來西亞":                   "MY",
		"Malaysia":               "MY",
		"泰国":                     "TH",
		"泰國":                     "TH",
		"Thailand":               "TH",
		"新加坡":                    "SG",
		"Singapore":              "SG",
		"阿联酋":                    "AE",
		"阿聯酋":                    "AE",
		"United Arab Emirates":   "AE",
		"沙特阿拉伯":                  "SA",
		"Saudi Arabia":           "SA",
		"南非":                     "ZA",
		"South Africa":           "ZA",
		"埃及":                     "EG",
		"Egypt":                  "EG",
		"尼日利亚":                   "NG",
		"尼日利亞":                   "NG",
		"Nigeria":                "NG",
		"肯尼亚":                    "KE",
		"肯尼亞":                    "KE",
		"Kenya":                  "KE",
		"摩洛哥":                    "MA",
		"Morocco":                "MA",
		"阿尔及利亚":                  "DZ",
		"阿爾及利亞":                  "DZ",
		"Algeria":                "DZ",
		"澳大利亚":                   "AU",
		"澳大利亞":                   "AU",
		"Australia":              "AU",
		"新西兰":                    "NZ",
		"新西蘭":                    "NZ",
		"New Zealand":            "NZ",
		"中国":                     "CN",
		"中國":                     "CN",
		"China":                  "CN",
		"台湾":                     "TW",
		"台灣":                     "TW",
		"Taiwan":                 "TW",
		"香港":                     "HK",
		"Hong Kong":              "HK",
		"澳门":                     "MO",
		"澳門":                     "MO",
		"Macau":                  "MO",
		"以色列":                    "IL",
		"Israel":                 "IL",
		"古巴":                     "CU",
		"Cuba":                   "CU",
		"伊朗":                     "IR",
		"Iran":                   "IR",
		"南苏丹":                    "SS",
		"南蘇丹":                    "SS",
		"South Sudan":            "SS",
		"苏丹":                     "SD",
		"蘇丹":                     "SD",
		"Sudan":                  "SD",
		"叙利亚":                    "SY",
		"敘利亞":                    "SY",
		"Syria":                  "SY",
		"安哥拉":                    "AO",
		"Angola":                 "AO",
		"玻利维亚":                   "BO",
		"玻利維亞":                   "BO",
		"Bolivia":                "BO",
		"保加利亚":                   "BG",
		"保加利亞":                   "BG",
		"Bulgaria":               "BG",
		"布基纳法索":                  "BF",
		"布基納法索":                  "BF",
		"Burkina Faso":           "BF",
		"喀麦隆":                    "CM",
		"喀麥隆":                    "CM",
		"Cameroon":               "CM",
		"科特迪瓦":                   "CI",
		"Côte d'Ivoire":          "CI",
		"刚果（金）":                  "CD",
		"剛果（金）":                  "CD",
		"Congo (Kinshasa)":       "CD",
		"海地":                     "HT",
		"Haiti":                  "HT",
		"老挝":                     "LA",
		"老撾":                     "LA",
		"Laos":                   "LA",
		"黎巴嫩":                    "LB",
		"Lebanon":                "LB",
		"摩纳哥":                    "MC",
		"摩納哥":                    "MC",
		"Monaco":                 "MC",
		"莫桑比克":                   "MZ",
		"Mozambique":             "MZ",
		"纳米比亚":                   "NA",
		"納米比亞":                   "NA",
		"Namibia":                "NA",
		"尼泊尔":                    "NP",
		"尼泊爾":                    "NP",
		"Nepal":                  "NP",
		"委内瑞拉":                   "VE",
		"委內瑞拉":                   "VE",
		"Venezuela":              "VE",
		"英属维尔京群岛":                "VG",
		"英屬維爾京群島":                "VG",
		"British Virgin Islands": "VG",
		"也门":                     "YE",
		"也門":                     "YE",
		"Yemen":                  "YE",
		"朝鲜":                     "KP",
		"朝鮮":                     "KP",
		"North Korea":            "KP",
		"缅甸":                     "MM",
		"緬甸":                     "MM",
		"Myanmar":                "MM",
		"柬埔寨":                    "KH",
		"Cambodia":               "KH",
		"丹麦":                     "DK",
		"丹麥":                     "DK",
		"Denmark":                "DK",
		"巴哈马":                    "BS",
		"巴哈馬":                    "BS",
		"Bahamas":                "BS",
		"罗马尼亚":                   "RO",
		"羅馬尼亞":                   "RO",
		"Romania":                "RO",
		"直布罗陀":                   "GI",
		"直布羅陀":                   "GI",
		"Gibraltar":              "GI",
		"马耳他":                    "MT",
		"馬耳他":                    "MT",
		"Malta":                  "MT",
		"立陶宛":                    "LT",
		"Lithuania":              "LT",
		"拉脱维亚":                   "LV",
		"拉脫維亞":                   "LV",
		"Latvia":                 "LV",
		"爱沙尼亚":                   "EE",
		"愛沙尼亞":                   "EE",
		"Estonia":                "EE",
		"根西岛":                    "GG",
		"根西島":                    "GG",
		"Guernsey":               "GG",
		"塞尔维亚":                   "RS",
		"塞爾維亞":                   "RS",
		"Serbia":                 "RS",
		"马恩岛":                    "IM",
		"馬恩島":                    "IM",
		"Isle of Man":            "IM",
		"希腊":                     "GR",
		"希臘":                     "GR",
		"Greece":                 "GR",
		"白俄罗斯":                   "BY",
		"白俄羅斯":                   "BY",
		"Belarus":                "BY",
		"乌克兰":                    "UA",
		"烏克蘭":                    "UA",
		"Ukraine":                "UA",
		"比利时":                    "BE",
		"比利時":                    "BE",
		"Belgium":                "BE",
		"格鲁吉亚":                   "GE",
		"格魯吉亞":                   "GE",
		"Georgia":                "GE",
		"俄罗斯":                    "RU",
		"俄羅斯":                    "RU",
		"Russia":                 "RU",
		"塞浦路斯":                   "CY",
		"Cyprus":                 "CY",
	}
	if code, ok := countryNameToCode[countryName]; ok {
		return code
	}
	l.Errorf("[getCountryCodeByName] 未知的国家名称: %s", countryName)
	return ""
}
