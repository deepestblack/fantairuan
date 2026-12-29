package main

import (
	"context"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

type sourceKind string

const (
	sourceKindMaccms   sourceKind = "maccms"
	sourceKindWogg     sourceKind = "wogg"
	sourceKindBilibili sourceKind = "bilibili"
	sourceKindJpan     sourceKind = "jpan"
	sourceKindMelost   sourceKind = "melost"
	sourceKindSeed     sourceKind = "seed"
	sourceKindHanju    sourceKind = "hanju"
	sourceKindBite     sourceKind = "bite"
	sourceKindHuya     sourceKind = "huya"
	sourceKindDouyu    sourceKind = "douyu"
	sourceKindJpys     sourceKind = "jpys"
	sourceKindHuashu   sourceKind = "huashu"
	sourceKindPianDi   sourceKind = "pian_di"
	sourceKindLibvio   sourceKind = "libvio"
	sourceKindRebo     sourceKind = "rebo"
	sourceKindFengyun  sourceKind = "fengyun"
	sourceKindNuomi    sourceKind = "nuomi"
	sourceKindMdd      sourceKind = "mdd"
	sourceKindGuazi    sourceKind = "guazi"
)

const (
	woggBaseURL      = "http://www.wogg.net"
	guangyingBaseURL = "https://apibfzy.com/api.php/provide/vod/"
	nailaoBaseURL    = "http://api.dyttcj.com/api.php/provide/vod/from/dyttm3u8/at/m3u8/"
	bilibiliAPIBase  = "https://api.bilibili.com"
	jpanBaseURL      = "https://so.252035.xyz"
	melostBaseURL    = "https://www.melost.cn"
	seedBaseURL      = "https://sidhub.cc"
	hanjuBaseURL     = "https://www.jennyhow.com"
	biteBaseURL      = "https://www.bttwo.life"
)

type categoryDef struct {
	ID   string
	Name string
}

type sourceDefinition struct {
	ID           string
	Name         string
	Description  string
	BaseURL      string
	Kind         sourceKind
	Capabilities []string
	Categories   []categoryDef
	// MinTimeoutMs 抬高该源的最低请求超时，用于上游稳定但极慢的站点。
	MinTimeoutMs int
}

func (s sourceDefinition) hasCapability(capability string) bool {
	for _, value := range s.Capabilities {
		if value == capability {
			return true
		}
	}
	return false
}

func (s sourceDefinition) spiderCategories() []spider.Category {
	result := make([]spider.Category, 0, len(s.Categories))
	for index, category := range s.Categories {
		result = append(result, spider.Category{
			ExternalID: s.ID + ":" + category.ID,
			Name:       truncate(cleanText(category.Name), 128),
			Order:      index + 1,
		})
	}
	return result
}

var (
	fullCapabilities   = []string{"home", "catalog", "search", "detail", "play_sources", "resolve_play"}
	htmlCapabilities   = []string{"home", "catalog", "search", "detail"}
	searchCapabilities = []string{"search", "detail"}
)

var vodSourceDefinitions = []sourceDefinition{
	{
		ID: "fantairuan-wogg", Name: "👽玩偶哥哥┃4K弹幕", BaseURL: woggBaseURL,
		Kind: sourceKindWogg, Capabilities: htmlCapabilities,
		Categories: []categoryDef{{"1", "电影"}, {"2", "剧集"}, {"44", "臻彩视界"}, {"6", "短漫剧"}, {"3", "动漫"}, {"4", "综艺"}, {"46", "纪录片"}, {"5", "音乐"}},
	},
	{
		ID: "fantairuan-guangying", Name: "🌞光影┃不卡", BaseURL: guangyingBaseURL,
		Kind: sourceKindMaccms, Capabilities: fullCapabilities, MinTimeoutMs: 40000,
	},
	{
		ID: "fantairuan-libo", Name: "🌟立播┃不卡", BaseURL: "https://www.libvio.io/",
		Kind: sourceKindLibvio, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"1", "电影"}, {"2", "剧集"}, {"4", "番剧"}, {"3", "综艺"}, {"15", "日韩"}, {"16", "欧美"}},
	},
	{
		ID: "fantairuan-guazi", Name: "👀瓜子┃不卡", BaseURL: guaziBaseURL,
		Kind: sourceKindGuazi, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"1", "电影"}, {"2", "电视剧"}, {"3", "综艺"}, {"4", "动漫"}},
	},
	{
		ID: "fantairuan-bite", Name: "🍄比特┃不卡", BaseURL: biteBaseURL,
		Kind: sourceKindBite, Capabilities: htmlCapabilities,
		Categories: []categoryDef{{"/movie", "电影"}, {"/tv", "剧集"}, {"/anime", "动漫"}},
	},
	{
		ID: "fantairuan-huasheng", Name: "🥜花生┃不卡", BaseURL: "https://www.wasu.cn/",
		Kind: sourceKindHuashu, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"961", "电影"}, {"962", "剧集"}, {"963", "少儿"}, {"965", "栏目"}, {"966", "新闻"}},
	},
	{
		ID: "fantairuan-nuomi", Name: "🍓糯米┃秒播", BaseURL: "https://vip.wwgz.cn:5200/",
		Kind: sourceKindNuomi, Capabilities: []string{"home", "catalog", "detail", "play_sources", "resolve_play"},
		Categories: []categoryDef{{"1", "电影"}, {"2", "电视剧"}, {"3", "综艺"}, {"4", "动漫"}, {"26", "短剧"}},
	},
	{
		ID: "fantairuan-wencai", Name: "💮文采┃秒播", BaseURL: "https://www.ghw9zwp5.com/",
		Kind: sourceKindJpys, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"1", "电影"}, {"2", "电视剧"}, {"3", "综艺"}, {"4", "动漫"}},
	},
	{
		ID: "fantairuan-nailao", Name: "🧀奶酪┃秒播", BaseURL: nailaoBaseURL,
		Kind: sourceKindMaccms, Capabilities: fullCapabilities,
	},
	{
		ID: "fantairuan-rebo", Name: "📺热播┃多线", BaseURL: "http://v.rbotv.cn/",
		Kind: sourceKindRebo, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"1", "电影"}, {"10", "内地"}, {"2", "韩剧"}, {"4", "日剧"}, {"5", "美剧"}, {"7", "泰剧"}, {"8", "港剧"}, {"9", "台剧"}, {"11", "动漫"}, {"13", "综艺"}},
	},
	{
		ID: "fantairuan-fengyun", Name: "☁️风云┃多线", BaseURL: "https://maihaolian.com/",
		Kind: sourceKindFengyun, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"5", "短剧"}, {"2", "电视剧"}, {"1", "电影"}, {"4", "动漫"}, {"3", "综艺"}, {"/label/qq", "腾讯VIP精选"}, {"/label/bli", "B站VIP精选"}, {"/label/youku", "优酷VIP精选"}},
	},
	{
		ID: "fantairuan-pidan", Name: "🏝皮蛋┃多线", BaseURL: "https://dongpian18.com/",
		Kind: sourceKindPianDi, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"all", "全部"}, {"movie", "电影"}, {"series", "剧集"}, {"anime", "动漫"}},
	},
	{
		ID: "fantairuan-hanju", Name: "🐱韩迷┃外剧", BaseURL: hanjuBaseURL,
		Kind: sourceKindHanju, Capabilities: htmlCapabilities,
		Categories: []categoryDef{{"1", "最新韩剧"}, {"2", "韩国电影"}, {"3", "韩国综艺"}, {"4", "韩国动漫"}},
	},
	{
		ID: "fantairuan-yuemi", Name: "🦊粤迷┃港剧", BaseURL: "https://mob.mddcloud.com.cn/",
		Kind: sourceKindMdd, Capabilities: []string{"home", "catalog", "detail", "play_sources", "resolve_play"},
		Categories:  []categoryDef{{"0", "剧集"}, {"1", "电影"}, {"2", "综艺"}},
		Description: "🦊粤迷┃港剧（无搜索：上游搜索接口对所有关键词都返回空数据，影视仓同样拿不到）",
	},
	{
		ID: "fantairuan-bili", Name: "🅱哔哔合集┃弹幕", BaseURL: bilibiliAPIBase,
		Kind: sourceKindBilibili, Capabilities: []string{"home", "search", "detail", "play_sources", "resolve_play"},
	},
	{
		ID: "fantairuan-zpan", Name: "🎈盘搜┃四盘", BaseURL: jpanBaseURL,
		Kind: sourceKindJpan, Capabilities: searchCapabilities,
		Description: "🎈盘搜┃四盘（仅搜索与详情：网盘聚合搜索，无首页/分类）",
	},
	{
		ID: "fantairuan-jpan", Name: "🦋易搜┃四盘", BaseURL: jpanBaseURL,
		Kind: sourceKindJpan, Capabilities: searchCapabilities,
		Description: "🦋易搜┃四盘（仅搜索与详情：网盘聚合搜索，无首页/分类）",
	},
	{
		ID: "fantairuan-ypanso", Name: "🐌盘她┃夸父", BaseURL: melostBaseURL,
		Kind: sourceKindMelost, Capabilities: searchCapabilities,
		Description: "🐌盘她┃夸父（仅搜索与详情：网盘聚合搜索，无首页/分类）",
	},
	{
		ID: "fantairuan-bpanso", Name: "🐞盘他┃嘟嘟", BaseURL: melostBaseURL,
		Kind: sourceKindMelost, Capabilities: searchCapabilities,
		Description: "🐞盘他┃嘟嘟（仅搜索与详情：网盘聚合搜索，无首页/分类）",
	},
	{
		ID: "fantairuan-seed", Name: "💡聚剧┃四盘", BaseURL: seedBaseURL,
		Kind: sourceKindSeed, Capabilities: htmlCapabilities,
		Categories: []categoryDef{{"1", "电影"}, {"2", "动漫"}, {"3", "剧集"}},
	},
	{
		ID: "fantairuan-huya", Name: "🐯虎牙┃直播", BaseURL: "https://www.huya.com/",
		Kind: sourceKindHuya, Capabilities: fullCapabilities,
		Categories: []categoryDef{{"8", "娱乐"}, {"1", "网游"}, {"2", "单机"}, {"3", "手游"}},
	},
	{
		ID: "fantairuan-douyu", Name: "🐟斗鱼┃直播", BaseURL: "https://www.douyu.com/",
		Kind: sourceKindDouyu, Capabilities: fullCapabilities,
		Categories: []categoryDef{
			{"LOL", "英雄联盟"}, {"wzry", "王者荣耀"}, {"jdqs", "绝地求生"}, {"yz", "颜值"},
			{"CFSY", "CF手游"}, {"DOTA2", "DOTA2"}, {"DNF", "DNF"}, {"hpjy", "和平精英"},
			{"HW", "户外"}, {"yqk", "一起看"}, {"ecy", "二次元"},
		},
	},
}

func sourceDefinitionByID(id string) (sourceDefinition, bool) {
	for _, definition := range vodSourceDefinitions {
		if definition.ID == id {
			return definition, true
		}
	}
	return sourceDefinition{}, false
}

func (p *vodPlugin) home(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	switch definition.Kind {
	case sourceKindMaccms:
		return p.maccmsHome(ctx, state, definition)
	case sourceKindWogg:
		return p.woggHome(ctx, state, definition)
	case sourceKindBilibili:
		return p.biliHome(ctx, state, definition)
	case sourceKindSeed:
		return p.seedHome(ctx, state, definition)
	case sourceKindHanju:
		return p.hanjuHome(ctx, state, definition)
	case sourceKindBite:
		return p.biteHome(ctx, state, definition)
	case sourceKindJpys:
		return p.jpysHome(ctx, state, definition)
	case sourceKindHuashu:
		return p.huashuHome(ctx, state, definition)
	case sourceKindPianDi:
		return p.pidanHome(ctx, state, definition)
	case sourceKindLibvio:
		return p.libvioHome(ctx, state, definition)
	case sourceKindRebo:
		return p.reboHome(ctx, state, definition)
	case sourceKindFengyun:
		return p.fengyunHome(ctx, state, definition)
	case sourceKindNuomi:
		return p.nuomiHome(ctx, state, definition)
	case sourceKindMdd:
		return p.mddHome(ctx, state, definition)
	case sourceKindGuazi:
		return p.guaziHome(ctx, state, definition)
	case sourceKindHuya:
		return p.huyaHome(ctx, state, definition)
	case sourceKindDouyu:
		return p.douyuHome(ctx, state, definition)
	default:
		return spider.HomeResult{}, business("UNSUPPORTED_CAPABILITY", "home is not supported by this source", false, nil)
	}
}

func (p *vodPlugin) categories(ctx context.Context, state sourceState, definition sourceDefinition) ([]spider.Category, error) {
	if definition.Kind == sourceKindMaccms {
		return p.maccmsCategories(ctx, state, definition)
	}
	categories := definition.spiderCategories()
	if categories == nil {
		categories = []spider.Category{}
	}
	return categories, nil
}

func (p *vodPlugin) catalogContent(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	switch definition.Kind {
	case sourceKindMaccms:
		return p.maccmsCatalog(ctx, state, definition, categoryID, page)
	case sourceKindWogg:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.woggCatalog(ctx, state, definition, categoryID, page)
	case sourceKindSeed:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.seedCatalog(ctx, state, definition, categoryID, page)
	case sourceKindHanju:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.hanjuCatalog(ctx, state, definition, categoryID, page)
	case sourceKindBite:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.biteCatalog(ctx, state, definition, categoryID, page)
	case sourceKindJpys:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.jpysCatalog(ctx, state, definition, categoryID, page)
	case sourceKindHuashu:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.huashuCatalog(ctx, state, definition, categoryID, page)
	case sourceKindPianDi:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.pidanCatalog(ctx, state, definition, categoryID, page)
	case sourceKindLibvio:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.libvioCatalog(ctx, state, definition, categoryID, page)
	case sourceKindRebo:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.reboCatalog(ctx, state, definition, categoryID, page)
	case sourceKindFengyun:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.fengyunCatalog(ctx, state, definition, categoryID, page)
	case sourceKindNuomi:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.nuomiCatalog(ctx, state, definition, categoryID, page)
	case sourceKindMdd:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.mddCatalog(ctx, state, definition, categoryID, page)
	case sourceKindGuazi:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.guaziCatalog(ctx, state, definition, categoryID, page)
	case sourceKindHuya:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.huyaCatalog(ctx, state, definition, categoryID, page)
	case sourceKindDouyu:
		if !definitionHasCategory(definition, categoryID) {
			return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
		}
		return p.douyuCatalog(ctx, state, definition, categoryID, page)
	default:
		return spider.PageResult[spider.MediaItem]{}, business("UNSUPPORTED_CAPABILITY", "catalog is not supported by this source", false, nil)
	}
}

func definitionHasCategory(definition sourceDefinition, categoryID string) bool {
	for _, category := range definition.Categories {
		if category.ID == categoryID {
			return true
		}
	}
	return false
}

func (p *vodPlugin) search(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	switch definition.Kind {
	case sourceKindMaccms:
		return p.maccmsSearch(ctx, state, definition, keyword, page)
	case sourceKindWogg:
		return p.woggSearch(ctx, state, definition, keyword, page)
	case sourceKindBilibili:
		return p.biliSearch(ctx, state, definition, keyword, page)
	case sourceKindJpan:
		return p.jpanSearch(ctx, state, definition, keyword, page)
	case sourceKindMelost:
		return p.melostSearch(ctx, state, definition, keyword, page)
	case sourceKindSeed:
		return p.seedSearch(ctx, state, definition, keyword, page)
	case sourceKindHanju:
		return p.hanjuSearch(ctx, state, definition, keyword, page)
	case sourceKindBite:
		return p.biteSearch(ctx, state, definition, keyword, page)
	case sourceKindHuya:
		return p.huyaSearch(ctx, state, definition, keyword, page)
	case sourceKindDouyu:
		return p.douyuSearch(ctx, state, definition, keyword, page)
	case sourceKindJpys:
		return p.jpysSearch(ctx, state, definition, keyword, page)
	case sourceKindHuashu:
		return p.huashuSearch(ctx, state, definition, keyword, page)
	case sourceKindPianDi:
		return p.pidanSearch(ctx, state, definition, keyword, page)
	case sourceKindLibvio:
		return p.libvioSearch(ctx, state, definition, keyword, page)
	case sourceKindRebo:
		return p.reboSearch(ctx, state, definition, keyword, page)
	case sourceKindFengyun:
		return p.fengyunSearch(ctx, state, definition, keyword, page)
	case sourceKindMdd:
		return spider.PageResult[spider.MediaItem]{}, business("UNSUPPORTED_CAPABILITY", "search is not supported by this source", false, nil)
	case sourceKindGuazi:
		return p.guaziSearch(ctx, state, definition, keyword, page)
	default:
		return spider.PageResult[spider.MediaItem]{}, business("UNSUPPORTED_CAPABILITY", "search is not supported by this source", false, nil)
	}
}

func (p *vodPlugin) detail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	switch definition.Kind {
	case sourceKindMaccms:
		return p.maccmsDetail(ctx, state, definition, externalID)
	case sourceKindWogg:
		return p.woggDetail(ctx, state, definition, externalID)
	case sourceKindBilibili:
		return p.biliDetail(ctx, state, definition, externalID)
	case sourceKindJpan, sourceKindMelost:
		return p.netdiskDetail(ctx, state, definition, externalID)
	case sourceKindSeed:
		return p.seedDetail(ctx, state, definition, externalID)
	case sourceKindHanju:
		return p.hanjuDetail(ctx, state, definition, externalID)
	case sourceKindBite:
		return p.biteDetail(ctx, state, definition, externalID)
	case sourceKindJpys:
		return p.jpysDetail(ctx, state, definition, externalID)
	case sourceKindHuashu:
		return p.huashuDetail(ctx, state, definition, externalID)
	case sourceKindPianDi:
		return p.pidanDetail(ctx, state, definition, externalID)
	case sourceKindLibvio:
		return p.libvioDetail(ctx, state, definition, externalID)
	case sourceKindRebo:
		return p.reboDetail(ctx, state, definition, externalID)
	case sourceKindFengyun:
		return p.fengyunDetail(ctx, state, definition, externalID)
	case sourceKindNuomi:
		return p.nuomiDetail(ctx, state, definition, externalID)
	case sourceKindMdd:
		return p.mddDetail(ctx, state, definition, externalID)
	case sourceKindGuazi:
		return p.guaziDetail(ctx, state, definition, externalID)
	case sourceKindHuya:
		return p.huyaDetail(ctx, state, definition, externalID)
	case sourceKindDouyu:
		return p.douyuDetail(ctx, state, definition, externalID)
	default:
		return spider.MediaDetail{}, business("UNSUPPORTED_CAPABILITY", "detail is not supported by this source", false, nil)
	}
}

func (p *vodPlugin) playSources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	switch definition.Kind {
	case sourceKindMaccms:
		return p.maccmsPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindBilibili:
		return p.biliPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindJpys:
		return p.jpysPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindHuashu:
		return p.huashuPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindPianDi:
		return p.pidanPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindLibvio:
		return p.libvioPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindRebo:
		return p.reboPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindFengyun:
		return p.fengyunPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindNuomi:
		return p.nuomiPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindMdd:
		return p.mddPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindGuazi:
		return p.guaziPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindHuya:
		return p.huyaPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	case sourceKindDouyu:
		return p.douyuPlaySources(ctx, state, definition, mediaExternalID, groupExternalID)
	default:
		return spider.EpisodeGroup{}, business("UNSUPPORTED_CAPABILITY", "play_sources is not supported by this source", false, nil)
	}
}

func (p *vodPlugin) resolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	switch definition.Kind {
	case sourceKindMaccms:
		return p.maccmsResolve(ctx, state, definition, ref)
	case sourceKindBilibili:
		return p.biliResolve(ctx, state, definition, ref)
	case sourceKindJpys:
		return p.jpysResolve(ctx, state, definition, ref)
	case sourceKindHuashu:
		return p.huashuResolve(ctx, state, definition, ref)
	case sourceKindPianDi:
		return p.pidanResolve(ctx, state, definition, ref)
	case sourceKindLibvio:
		return p.libvioResolve(ctx, state, definition, ref)
	case sourceKindRebo:
		return p.reboResolve(ctx, state, definition, ref)
	case sourceKindFengyun:
		return p.fengyunResolve(ctx, state, definition, ref)
	case sourceKindNuomi:
		return p.nuomiResolve(ctx, state, definition, ref)
	case sourceKindMdd:
		return p.mddResolve(ctx, state, definition, ref)
	case sourceKindGuazi:
		return p.guaziResolve(ctx, state, definition, ref)
	case sourceKindHuya:
		return p.huyaResolve(ctx, state, definition, ref)
	case sourceKindDouyu:
		return p.douyuResolve(ctx, state, definition, ref)
	default:
		return spider.ResolveResult{}, business("UNSUPPORTED_CAPABILITY", "resolve_play is not supported by this source", false, nil)
	}
}
