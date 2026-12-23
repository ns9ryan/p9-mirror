package catalog

import (
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/core/rpc/coreclient"
)

const i18nGroupBase = "base" // 基础数据多语言分组

// platformBaseI18n 返回Platform Base全部多语言数据
func platformBaseI18n() []*coreclient.I18NItem {
	var out []*coreclient.I18NItem

	out = append(out, menuI18n()...)
	out = append(out, apiI18n()...)
	out = append(out, baseDataI18n()...)

	return out
}

// menuI18n 返回菜单多语言数据
func menuI18n() []*coreclient.I18NItem {
	var out []*coreclient.I18NItem

	// 基础数据
	addI18n(&out, i18n.GroupMenu, "menu.route.baseData", "基础数据", "基礎數據", "Base data")

	// 时区
	addI18n(&out, i18n.GroupMenu, "menu.route.timezone", "时区管理", "時區管理", "Timezones")
	addI18n(&out, i18n.GroupMenu, "menu.route.timezoneUpdate", "编辑时区", "編輯時區", "Edit timezone")
	addI18n(&out, i18n.GroupMenu, "menu.route.timezoneReorder", "调整时区排序", "調整時區排序", "Reorder timezones")

	// 货币
	addI18n(&out, i18n.GroupMenu, "menu.route.currency", "货币管理", "貨幣管理", "Currencies")
	addI18n(&out, i18n.GroupMenu, "menu.route.currencyUpdate", "编辑货币", "編輯貨幣", "Edit currency")
	addI18n(&out, i18n.GroupMenu, "menu.route.currencyReorder", "调整货币排序", "調整貨幣排序", "Reorder currencies")

	// 国家地区
	addI18n(&out, i18n.GroupMenu, "menu.route.region", "国家地区", "國家地區", "Countries and regions")
	addI18n(&out, i18n.GroupMenu, "menu.route.regionUpdate", "编辑国家地区", "編輯國家地區", "Edit country or region")
	addI18n(&out, i18n.GroupMenu, "menu.route.regionReorder", "调整国家地区排序", "調整國家地區排序", "Reorder countries and regions")

	// 默认 VIP 图标：以下翻译键与菜单标题或接口 Description 对应。
	addI18n(&out, i18n.GroupMenu, "menu.route.vipDefaultIcon", "默认 VIP 图标", "預設 VIP 圖示", "Default VIP icons")
	addI18n(&out, i18n.GroupMenu, "menu.route.vipDefaultIconSave", "保存默认 VIP 图标", "儲存預設 VIP 圖示", "Save default VIP icons")
	addI18n(&out, i18n.GroupMenu, "menu.route.vipDefaultIconUpload", "上传默认 VIP 图标", "上傳預設 VIP 圖示", "Upload default VIP icon")

	return out
}

// apiI18n 返回API多语言数据
func apiI18n() []*coreclient.I18NItem {
	var out []*coreclient.I18NItem

	// 时区
	addI18n(&out, i18n.GroupAPI, "api.timezoneUpdate", "更新时区", "更新時區", "Update timezone")
	addI18n(&out, i18n.GroupAPI, "api.timezoneGet", "时区详情", "時區詳情", "Timezone detail")
	addI18n(&out, i18n.GroupAPI, "api.timezoneList", "时区列表", "時區列表", "Timezone list")
	addI18n(&out, i18n.GroupAPI, "api.timezoneListAll", "全部时区", "全部時區", "All timezones")
	addI18n(&out, i18n.GroupAPI, "api.timezoneReorder", "调整时区排序", "調整時區排序", "Reorder timezones")

	// 货币
	addI18n(&out, i18n.GroupAPI, "api.currencyUpdate", "更新货币", "更新貨幣", "Update currency")
	addI18n(&out, i18n.GroupAPI, "api.currencyGet", "货币详情", "貨幣詳情", "Currency detail")
	addI18n(&out, i18n.GroupAPI, "api.currencyList", "货币列表", "貨幣列表", "Currency list")
	addI18n(&out, i18n.GroupAPI, "api.currencyListAll", "全部货币", "全部貨幣", "All currencies")
	addI18n(&out, i18n.GroupAPI, "api.currencyReorder", "调整货币排序", "調整貨幣排序", "Reorder currencies")

	// 国家地区
	addI18n(&out, i18n.GroupAPI, "api.regionUpdate", "更新国家地区", "更新國家地區", "Update country or region")
	addI18n(&out, i18n.GroupAPI, "api.regionGet", "国家地区详情", "國家地區詳情", "Country or region detail")
	addI18n(&out, i18n.GroupAPI, "api.regionList", "国家地区列表", "國家地區列表", "Country and region list")
	addI18n(&out, i18n.GroupAPI, "api.regionListAll", "全部国家地区", "全部國家地區", "All countries and regions")
	addI18n(&out, i18n.GroupAPI, "api.regionReorder", "调整国家地区排序", "調整國家地區排序", "Reorder countries and regions")

	// 默认 VIP 图标：以下翻译键与菜单标题或接口 Description 对应。
	addI18n(&out, i18n.GroupAPI, "api.vipDefaultIconListAll", "默认 VIP 图标列表", "預設 VIP 圖示列表", "Default VIP icon list")
	addI18n(&out, i18n.GroupAPI, "api.vipDefaultIconSave", "保存默认 VIP 图标", "儲存預設 VIP 圖示", "Save default VIP icons")
	// 统一素材上传：接口目录名称及各场景共用的错误提示。
	addI18n(&out, i18n.GroupAPI, "resource", "图片素材", "圖片素材", "Image resources")
	addI18n(&out, i18n.GroupAPI, "api.resourceUpload", "上传图片素材", "上傳圖片素材", "Upload image resource")
	addI18n(&out, i18n.GroupError, "resource.invalidFile",
		"图片格式、尺寸或大小不符合场景要求", "圖片格式、尺寸或大小不符合場景要求",
		"Image does not meet the scene requirements")
	addI18n(&out, i18n.GroupError, "resource.uploadFailed", "图片上传失败", "圖片上傳失敗", "Image upload failed")

	return out
}

// baseDataI18n 返回基础数据多语言数据
func baseDataI18n() []*coreclient.I18NItem {
	var out []*coreclient.I18NItem

	// ==================== 时区 ====================

	// 全球
	addI18n(&out, i18nGroupBase, "base.timezone.etc_utc.name", "协调世界时", "協調世界時", "Coordinated Universal Time")

	// 北美洲
	addI18n(&out, i18nGroupBase, "base.timezone.america_new_york.name", "纽约时间", "紐約時間", "New York Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_chicago.name", "芝加哥时间", "芝加哥時間", "Chicago Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_denver.name", "丹佛时间", "丹佛時間", "Denver Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_los_angeles.name", "洛杉矶时间", "洛杉磯時間", "Los Angeles Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_toronto.name", "多伦多时间", "多倫多時間", "Toronto Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_vancouver.name", "温哥华时间", "溫哥華時間", "Vancouver Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_mexico_city.name", "墨西哥城时间", "墨西哥城時間", "Mexico City Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_tijuana.name", "蒂华纳时间", "蒂華納時間", "Tijuana Time")

	// 南美洲
	addI18n(&out, i18nGroupBase, "base.timezone.america_sao_paulo.name", "巴西利亚时间", "巴西利亞時間", "Brasilia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_manaus.name", "马瑙斯时间", "馬瑙斯時間", "Manaus Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_argentina_buenos_aires.name", "布宜诺斯艾利斯时间", "布宜諾斯艾利斯時間", "Buenos Aires Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_bogota.name", "波哥大时间", "波哥大時間", "Bogota Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_santiago.name", "圣地亚哥时间", "聖地牙哥時間", "Santiago Time")
	addI18n(&out, i18nGroupBase, "base.timezone.america_lima.name", "利马时间", "利馬時間", "Lima Time")

	// 欧洲
	addI18n(&out, i18nGroupBase, "base.timezone.europe_london.name", "伦敦时间", "倫敦時間", "London Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_berlin.name", "柏林时间", "柏林時間", "Berlin Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_paris.name", "巴黎时间", "巴黎時間", "Paris Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_rome.name", "罗马时间", "羅馬時間", "Rome Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_madrid.name", "马德里时间", "馬德里時間", "Madrid Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_lisbon.name", "里斯本时间", "里斯本時間", "Lisbon Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_amsterdam.name", "阿姆斯特丹时间", "阿姆斯特丹時間", "Amsterdam Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_zurich.name", "苏黎世时间", "蘇黎世時間", "Zurich Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_warsaw.name", "华沙时间", "華沙時間", "Warsaw Time")
	addI18n(&out, i18nGroupBase, "base.timezone.europe_stockholm.name", "斯德哥尔摩时间", "斯德哥爾摩時間", "Stockholm Time")

	// 亚洲
	addI18n(&out, i18nGroupBase, "base.timezone.asia_tokyo.name", "日本标准时间", "日本標準時間", "Japan Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_seoul.name", "韩国标准时间", "韓國標準時間", "Korea Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_kolkata.name", "印度标准时间", "印度標準時間", "India Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_ho_chi_minh.name", "越南时间", "越南時間", "Vietnam Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_manila.name", "菲律宾时间", "菲律賓時間", "Philippine Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_jakarta.name", "印度尼西亚西部时间", "印度尼西亞西部時間", "Western Indonesia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_makassar.name", "印度尼西亚中部时间", "印度尼西亞中部時間", "Central Indonesia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_jayapura.name", "印度尼西亚东部时间", "印度尼西亞東部時間", "Eastern Indonesia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_kuala_lumpur.name", "马来西亚时间", "馬來西亞時間", "Malaysia Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_bangkok.name", "泰国时间", "泰國時間", "Thailand Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_singapore.name", "新加坡标准时间", "新加坡標準時間", "Singapore Standard Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_dubai.name", "迪拜时间", "杜拜時間", "Dubai Time")
	addI18n(&out, i18nGroupBase, "base.timezone.asia_riyadh.name", "利雅得时间", "利雅得時間", "Riyadh Time")

	// 非洲
	addI18n(&out, i18nGroupBase, "base.timezone.africa_johannesburg.name", "约翰内斯堡时间", "約翰尼斯堡時間", "Johannesburg Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_cairo.name", "开罗时间", "開羅時間", "Cairo Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_lagos.name", "拉各斯时间", "拉各斯時間", "Lagos Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_nairobi.name", "内罗毕时间", "奈洛比時間", "Nairobi Time")
	addI18n(&out, i18nGroupBase, "base.timezone.africa_casablanca.name", "卡萨布兰卡时间", "卡薩布蘭卡時間", "Casablanca Time")

	// 大洋洲
	addI18n(&out, i18nGroupBase, "base.timezone.australia_sydney.name", "悉尼时间", "雪梨時間", "Sydney Time")
	addI18n(&out, i18nGroupBase, "base.timezone.australia_brisbane.name", "布里斯班时间", "布里斯本時間", "Brisbane Time")
	addI18n(&out, i18nGroupBase, "base.timezone.australia_adelaide.name", "阿德莱德时间", "阿德雷德時間", "Adelaide Time")
	addI18n(&out, i18nGroupBase, "base.timezone.australia_perth.name", "珀斯时间", "伯斯時間", "Perth Time")
	addI18n(&out, i18nGroupBase, "base.timezone.pacific_auckland.name", "奥克兰时间", "奧克蘭時間", "Auckland Time")

	// ==================== 货币 ====================

	// 数字货币
	addI18n(&out, i18nGroupBase, "base.currency.usdt.name", "泰达币", "泰達幣", "Tether")

	// 北美洲
	addI18n(&out, i18nGroupBase, "base.currency.usd.name", "美元", "美元", "US Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.cad.name", "加拿大元", "加拿大元", "Canadian Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.mxn.name", "墨西哥比索", "墨西哥披索", "Mexican Peso")

	// 南美洲
	addI18n(&out, i18nGroupBase, "base.currency.brl.name", "巴西雷亚尔", "巴西雷亞爾", "Brazilian Real")
	addI18n(&out, i18nGroupBase, "base.currency.ars.name", "阿根廷比索", "阿根廷披索", "Argentine Peso")
	addI18n(&out, i18nGroupBase, "base.currency.cop.name", "哥伦比亚比索", "哥倫比亞披索", "Colombian Peso")
	addI18n(&out, i18nGroupBase, "base.currency.clp.name", "智利比索", "智利披索", "Chilean Peso")
	addI18n(&out, i18nGroupBase, "base.currency.pen.name", "秘鲁索尔", "秘魯索爾", "Peruvian Sol")

	// 欧洲
	addI18n(&out, i18nGroupBase, "base.currency.gbp.name", "英镑", "英鎊", "British Pound")
	addI18n(&out, i18nGroupBase, "base.currency.eur.name", "欧元", "歐元", "Euro")
	addI18n(&out, i18nGroupBase, "base.currency.chf.name", "瑞士法郎", "瑞士法郎", "Swiss Franc")
	addI18n(&out, i18nGroupBase, "base.currency.pln.name", "波兰兹罗提", "波蘭茲羅提", "Polish Zloty")
	addI18n(&out, i18nGroupBase, "base.currency.sek.name", "瑞典克朗", "瑞典克朗", "Swedish Krona")

	// 亚洲
	addI18n(&out, i18nGroupBase, "base.currency.jpy.name", "日元", "日圓", "Japanese Yen")
	addI18n(&out, i18nGroupBase, "base.currency.krw.name", "韩元", "韓元", "South Korean Won")
	addI18n(&out, i18nGroupBase, "base.currency.inr.name", "印度卢比", "印度盧比", "Indian Rupee")
	addI18n(&out, i18nGroupBase, "base.currency.vnd.name", "越南盾", "越南盾", "Vietnamese Dong")
	addI18n(&out, i18nGroupBase, "base.currency.php.name", "菲律宾比索", "菲律賓比索", "Philippine Peso")
	addI18n(&out, i18nGroupBase, "base.currency.idr.name", "印度尼西亚卢比", "印度尼西亞盧比", "Indonesian Rupiah")
	addI18n(&out, i18nGroupBase, "base.currency.myr.name", "马来西亚林吉特", "馬來西亞林吉特", "Malaysian Ringgit")
	addI18n(&out, i18nGroupBase, "base.currency.thb.name", "泰铢", "泰銖", "Thai Baht")
	addI18n(&out, i18nGroupBase, "base.currency.sgd.name", "新加坡元", "新加坡元", "Singapore Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.aed.name", "阿联酋迪拉姆", "阿聯酋迪拉姆", "UAE Dirham")
	addI18n(&out, i18nGroupBase, "base.currency.sar.name", "沙特里亚尔", "沙特里亞爾", "Saudi Riyal")

	// 非洲
	addI18n(&out, i18nGroupBase, "base.currency.zar.name", "南非兰特", "南非蘭特", "South African Rand")
	addI18n(&out, i18nGroupBase, "base.currency.egp.name", "埃及镑", "埃及鎊", "Egyptian Pound")
	addI18n(&out, i18nGroupBase, "base.currency.ngn.name", "尼日利亚奈拉", "奈及利亞奈拉", "Nigerian Naira")
	addI18n(&out, i18nGroupBase, "base.currency.kes.name", "肯尼亚先令", "肯亞先令", "Kenyan Shilling")
	addI18n(&out, i18nGroupBase, "base.currency.mad.name", "摩洛哥迪拉姆", "摩洛哥迪拉姆", "Moroccan Dirham")

	// 大洋洲
	addI18n(&out, i18nGroupBase, "base.currency.aud.name", "澳大利亚元", "澳大利亞元", "Australian Dollar")
	addI18n(&out, i18nGroupBase, "base.currency.nzd.name", "新西兰元", "紐西蘭元", "New Zealand Dollar")

	// ==================== 国家地区 ====================

	// 北美洲
	addI18n(&out, i18nGroupBase, "base.region.us.name", "美国", "美國", "United States")
	addI18n(&out, i18nGroupBase, "base.region.ca.name", "加拿大", "加拿大", "Canada")
	addI18n(&out, i18nGroupBase, "base.region.mx.name", "墨西哥", "墨西哥", "Mexico")

	// 南美洲
	addI18n(&out, i18nGroupBase, "base.region.br.name", "巴西", "巴西", "Brazil")
	addI18n(&out, i18nGroupBase, "base.region.ar.name", "阿根廷", "阿根廷", "Argentina")
	addI18n(&out, i18nGroupBase, "base.region.co.name", "哥伦比亚", "哥倫比亞", "Colombia")
	addI18n(&out, i18nGroupBase, "base.region.cl.name", "智利", "智利", "Chile")
	addI18n(&out, i18nGroupBase, "base.region.pe.name", "秘鲁", "秘魯", "Peru")

	// 欧洲
	addI18n(&out, i18nGroupBase, "base.region.gb.name", "英国", "英國", "United Kingdom")
	addI18n(&out, i18nGroupBase, "base.region.de.name", "德国", "德國", "Germany")
	addI18n(&out, i18nGroupBase, "base.region.fr.name", "法国", "法國", "France")
	addI18n(&out, i18nGroupBase, "base.region.it.name", "意大利", "意大利", "Italy")
	addI18n(&out, i18nGroupBase, "base.region.es.name", "西班牙", "西班牙", "Spain")
	addI18n(&out, i18nGroupBase, "base.region.pt.name", "葡萄牙", "葡萄牙", "Portugal")
	addI18n(&out, i18nGroupBase, "base.region.nl.name", "荷兰", "荷蘭", "Netherlands")
	addI18n(&out, i18nGroupBase, "base.region.ch.name", "瑞士", "瑞士", "Switzerland")
	addI18n(&out, i18nGroupBase, "base.region.pl.name", "波兰", "波蘭", "Poland")
	addI18n(&out, i18nGroupBase, "base.region.se.name", "瑞典", "瑞典", "Sweden")

	// 亚洲
	addI18n(&out, i18nGroupBase, "base.region.jp.name", "日本", "日本", "Japan")
	addI18n(&out, i18nGroupBase, "base.region.kr.name", "韩国", "韓國", "South Korea")
	addI18n(&out, i18nGroupBase, "base.region.in.name", "印度", "印度", "India")
	addI18n(&out, i18nGroupBase, "base.region.vn.name", "越南", "越南", "Vietnam")
	addI18n(&out, i18nGroupBase, "base.region.ph.name", "菲律宾", "菲律賓", "Philippines")
	addI18n(&out, i18nGroupBase, "base.region.id.name", "印度尼西亚", "印度尼西亞", "Indonesia")
	addI18n(&out, i18nGroupBase, "base.region.my.name", "马来西亚", "馬來西亞", "Malaysia")
	addI18n(&out, i18nGroupBase, "base.region.th.name", "泰国", "泰國", "Thailand")
	addI18n(&out, i18nGroupBase, "base.region.sg.name", "新加坡", "新加坡", "Singapore")
	addI18n(&out, i18nGroupBase, "base.region.ae.name", "阿联酋", "阿聯酋", "United Arab Emirates")
	addI18n(&out, i18nGroupBase, "base.region.sa.name", "沙特阿拉伯", "沙特阿拉伯", "Saudi Arabia")

	// 非洲
	addI18n(&out, i18nGroupBase, "base.region.za.name", "南非", "南非", "South Africa")
	addI18n(&out, i18nGroupBase, "base.region.eg.name", "埃及", "埃及", "Egypt")
	addI18n(&out, i18nGroupBase, "base.region.ng.name", "尼日利亚", "尼日利亞", "Nigeria")
	addI18n(&out, i18nGroupBase, "base.region.ke.name", "肯尼亚", "肯尼亞", "Kenya")
	addI18n(&out, i18nGroupBase, "base.region.ma.name", "摩洛哥", "摩洛哥", "Morocco")

	// 大洋洲
	addI18n(&out, i18nGroupBase, "base.region.au.name", "澳大利亚", "澳大利亞", "Australia")
	addI18n(&out, i18nGroupBase, "base.region.nz.name", "新西兰", "新西蘭", "New Zealand")

	addI18n(&out, i18nGroupBase, "base.region.cn.name", "中国", "中國", "China")
	addI18n(&out, i18nGroupBase, "base.region.tw.name", "台湾", "台灣", "Taiwan")
	addI18n(&out, i18nGroupBase, "base.region.hk.name", "香港", "香港", "Hong Kong")
	addI18n(&out, i18nGroupBase, "base.region.mo.name", "澳门", "澳門", "Macau")
	addI18n(&out, i18nGroupBase, "base.region.il.name", "以色列", "以色列", "Israel")
	addI18n(&out, i18nGroupBase, "base.region.cu.name", "古巴", "古巴", "Cuba")
	addI18n(&out, i18nGroupBase, "base.region.ir.name", "伊朗", "伊朗", "Iran")
	addI18n(&out, i18nGroupBase, "base.region.ss.name", "南苏丹", "南蘇丹", "South Sudan")
	addI18n(&out, i18nGroupBase, "base.region.sd.name", "苏丹", "蘇丹", "Sudan")
	addI18n(&out, i18nGroupBase, "base.region.sy.name", "叙利亚", "敘利亞", "Syria")
	addI18n(&out, i18nGroupBase, "base.region.dz.name", "阿尔及利亚", "阿爾及利亞", "Algeria")
	addI18n(&out, i18nGroupBase, "base.region.ao.name", "安哥拉", "安哥拉", "Angola")
	addI18n(&out, i18nGroupBase, "base.region.bo.name", "玻利维亚", "玻利維亞", "Bolivia")
	addI18n(&out, i18nGroupBase, "base.region.bg.name", "保加利亚", "保加利亞", "Bulgaria")
	addI18n(&out, i18nGroupBase, "base.region.bf.name", "布基纳法索", "布基納法索", "Burkina Faso")
	addI18n(&out, i18nGroupBase, "base.region.cm.name", "喀麦隆", "喀麥隆", "Cameroon")
	addI18n(&out, i18nGroupBase, "base.region.ci.name", "科特迪瓦", "科特迪瓦", "Côte d'Ivoire")
	addI18n(&out, i18nGroupBase, "base.region.cd.name", "刚果（金）", "剛果（金）", "Congo (Kinshasa)")
	addI18n(&out, i18nGroupBase, "base.region.ht.name", "海地", "海地", "Haiti")
	addI18n(&out, i18nGroupBase, "base.region.la.name", "老挝", "老撾", "Laos")
	addI18n(&out, i18nGroupBase, "base.region.lb.name", "黎巴嫩", "黎巴嫩", "Lebanon")
	addI18n(&out, i18nGroupBase, "base.region.mc.name", "摩纳哥", "摩納哥", "Monaco")
	addI18n(&out, i18nGroupBase, "base.region.mz.name", "莫桑比克", "莫桑比克", "Mozambique")
	addI18n(&out, i18nGroupBase, "base.region.na.name", "纳米比亚", "納米比亞", "Namibia")
	addI18n(&out, i18nGroupBase, "base.region.np.name", "尼泊尔", "尼泊爾", "Nepal")
	addI18n(&out, i18nGroupBase, "base.region.ve.name", "委内瑞拉", "委內瑞拉", "Venezuela")
	addI18n(&out, i18nGroupBase, "base.region.vg.name", "英属维尔京群岛", "英屬維爾京群島", "British Virgin Islands")
	addI18n(&out, i18nGroupBase, "base.region.ye.name", "也门", "也門", "Yemen")
	addI18n(&out, i18nGroupBase, "base.region.kp.name", "朝鲜", "朝鮮", "North Korea")
	addI18n(&out, i18nGroupBase, "base.region.mm.name", "缅甸", "緬甸", "Myanmar")
	addI18n(&out, i18nGroupBase, "base.region.kh.name", "柬埔寨", "柬埔寨", "Cambodia")
	addI18n(&out, i18nGroupBase, "base.region.dk.name", "丹麦", "丹麥", "Denmark")
	addI18n(&out, i18nGroupBase, "base.region.bs.name", "巴哈马", "巴哈馬", "Bahamas")
	addI18n(&out, i18nGroupBase, "base.region.ro.name", "罗马尼亚", "羅馬尼亞", "Romania")
	addI18n(&out, i18nGroupBase, "base.region.gi.name", "直布罗陀", "直布羅陀", "Gibraltar")
	addI18n(&out, i18nGroupBase, "base.region.mt.name", "马耳他", "馬耳他", "Malta")
	addI18n(&out, i18nGroupBase, "base.region.lt.name", "立陶宛", "立陶宛", "Lithuania")
	addI18n(&out, i18nGroupBase, "base.region.lv.name", "拉脱维亚", "拉脫維亞", "Latvia")
	addI18n(&out, i18nGroupBase, "base.region.ee.name", "爱沙尼亚", "愛沙尼亞", "Estonia")
	addI18n(&out, i18nGroupBase, "base.region.gg.name", "根西岛", "根西島", "Guernsey")
	addI18n(&out, i18nGroupBase, "base.region.rs.name", "塞尔维亚", "塞爾維亞", "Serbia")
	addI18n(&out, i18nGroupBase, "base.region.im.name", "马恩岛", "馬恩島", "Isle of Man")
	addI18n(&out, i18nGroupBase, "base.region.gr.name", "希腊", "希臘", "Greece")
	addI18n(&out, i18nGroupBase, "base.region.by.name", "白俄罗斯", "白俄羅斯", "Belarus")
	addI18n(&out, i18nGroupBase, "base.region.ua.name", "乌克兰", "烏克蘭", "Ukraine")
	addI18n(&out, i18nGroupBase, "base.region.be.name", "比利时", "比利時", "Belgium")
	addI18n(&out, i18nGroupBase, "base.region.ge.name", "格鲁吉亚", "格魯吉亞", "Georgia")
	addI18n(&out, i18nGroupBase, "base.region.ru.name", "俄罗斯", "俄羅斯", "Russia")
	addI18n(&out, i18nGroupBase, "base.region.cy.name", "塞浦路斯", "塞浦路斯", "Cyprus")
	return out
}

// addI18n 添加Platform站点的简体中文、繁体中文和英文翻译
func addI18n(out *[]*coreclient.I18NItem, group, key, zh, hk, en string) {
	*out = append(*out,
		&coreclient.I18NItem{I18NCode: i18n.CodePlatform, I18NGroup: group, TransKey: key, Lang: i18n.LangZH, Value: zh},
		&coreclient.I18NItem{I18NCode: i18n.CodePlatform, I18NGroup: group, TransKey: key, Lang: i18n.LangHK, Value: hk},
		&coreclient.I18NItem{I18NCode: i18n.CodePlatform, I18NGroup: group, TransKey: key, Lang: i18n.LangEN, Value: en},
	)
}
