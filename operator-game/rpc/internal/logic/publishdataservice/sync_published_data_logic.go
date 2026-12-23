package publishdataservicelogic

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
	pg "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type SyncPublishedDataLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSyncPublishedDataLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SyncPublishedDataLogic {
	return &SyncPublishedDataLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 同步已发布的游戏数据到分站
func (l *SyncPublishedDataLogic) SyncPublishedData(in *operator_game.SyncPublishedDataRequest) (*operator_game.SyncPublishedDataResp, error) {
	return l.handle(in)
}

// 异步处理
func (l *SyncPublishedDataLogic) handle(in *operator_game.SyncPublishedDataRequest) (*operator_game.SyncPublishedDataResp, error) {
	opCode := in.OpCode
	if opCode == "" {
		l.Errorf("[RPC] 分站代码为空")
		return &operator_game.SyncPublishedDataResp{
			Success: false,
			Message: "分站代码不能为空",
		}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ctx = ctxdata.WithOperatorCode(ctx, opCode)

	resp := &operator_game.SyncPublishedDataResp{
		Success: true,
		Message: "同步成功",
	}

	startTime := time.Now()
	var categoryTime, providerTime, channelTime, gameTime, tagTime, homepageTime time.Duration

	l.Infof("[RPC] ========== 开始同步已发布的游戏数据 ==========")
	l.Infof("[RPC] 分站代码: %s", opCode)

	// 1. 同步游戏分类
	l.Infof("[RPC] [1/6] 开始同步游戏分类...")
	step1Start := time.Now()
	categoryResp, err := l.syncPublishedGameCategory(ctx)
	categoryTime = time.Since(step1Start)
	if err != nil {
		l.Errorf("[RPC] 同步游戏分类失败: %v", err)
		categoryResp = &operator_game.SyncStatistic{
			Failed:       1,
			FailedReason: err.Error(),
		}
	}
	resp.CategoryStat = categoryResp
	l.Infof("[RPC] [1/6] 游戏分类同步完成: 总计=%d, 成功=%d, 失败=%d, 耗时=%v", categoryResp.Total, categoryResp.Success, categoryResp.Failed, categoryTime)

	// 2. 同步游戏供应商
	l.Infof("[RPC] [2/6] 开始同步游戏供应商...")
	step2Start := time.Now()
	providerResp, err := l.syncPublishedGameProvider(ctx)
	providerTime = time.Since(step2Start)
	if err != nil {
		l.Errorf("[RPC] 同步游戏供应商失败: %v", err)
		providerResp = &operator_game.SyncStatistic{
			Failed:       1,
			FailedReason: err.Error(),
		}
	}
	resp.ProviderStat = providerResp
	l.Infof("[RPC] [2/6] 游戏供应商同步完成: 总计=%d, 成功=%d, 失败=%d, 耗时=%v", providerResp.Total, providerResp.Success, providerResp.Failed, providerTime)

	// 3. 同步游戏渠道
	l.Infof("[RPC] [3/6] 开始同步游戏渠道...")
	step3Start := time.Now()
	channelResp, err := l.syncPublishedGameChannel(ctx)
	channelTime = time.Since(step3Start)
	if err != nil {
		l.Errorf("[RPC] 同步游戏渠道失败: %v", err)
		channelResp = &operator_game.SyncStatistic{
			Failed:       1,
			FailedReason: err.Error(),
		}
	}
	resp.ChannelStat = channelResp
	l.Infof("[RPC] [3/6] 游戏渠道同步完成: 总计=%d, 成功=%d, 失败=%d, 耗时=%v", channelResp.Total, channelResp.Success, channelResp.Failed, channelTime)

	// 4. 同步游戏
	l.Infof("[RPC] [4/6] 开始同步游戏...")
	step4Start := time.Now()
	gameResp, err := l.syncPublishedGame(ctx)
	gameTime = time.Since(step4Start)
	if err != nil {
		l.Errorf("[RPC] 同步游戏失败: %v", err)
		gameResp = &operator_game.SyncStatistic{
			Failed:       1,
			FailedReason: err.Error(),
		}
	}
	resp.GameStat = gameResp
	l.Infof("[RPC] [4/6] 游戏同步完成: 总计=%d, 成功=%d, 失败=%d, 耗时=%v", gameResp.Total, gameResp.Success, gameResp.Failed, gameTime)

	// 5-6. 并行同步游戏标签和首页版面
	l.Infof("[RPC] [5-6/6] 开始并行同步游戏标签和首页版面...")
	step56Start := time.Now()

	var tagResp, homepageResp *operator_game.SyncStatistic
	var tagErr, homepageErr error
	var wg sync.WaitGroup

	// 并行同步游戏标签
	wg.Add(1)
	go func() {
		defer wg.Done()
		tagResp, tagErr = l.syncPublishedGameTag(ctx)
	}()

	// 并行同步首页版面
	wg.Add(1)
	go func() {
		defer wg.Done()
		homepageResp, homepageErr = l.syncPublishedGameHomepageLayout(ctx)
	}()

	wg.Wait()
	parallelTime := time.Since(step56Start)
	tagTime = parallelTime
	homepageTime = parallelTime

	// 处理游戏标签结果
	if tagErr != nil {
		l.Errorf("[RPC] 同步游戏标签失败: %v", tagErr)
		tagResp = &operator_game.SyncStatistic{
			Failed:       1,
			FailedReason: tagErr.Error(),
		}
	}
	resp.TagStat = tagResp
	l.Infof("[RPC] [5/6] 游戏标签同步完成: 总计=%d, 成功=%d, 失败=%d", tagResp.Total, tagResp.Success, tagResp.Failed)

	// 处理首页版面结果
	if homepageErr != nil {
		l.Errorf("[RPC] 同步首页版面失败: %v", homepageErr)
		homepageResp = &operator_game.SyncStatistic{
			Failed:       1,
			FailedReason: homepageErr.Error(),
		}
	}
	resp.HomepageLayoutStat = homepageResp
	l.Infof("[RPC] [6/6] 首页版面同步完成: 总计=%d, 成功=%d, 失败=%d, 耗时=%v", homepageResp.Total, homepageResp.Success, homepageResp.Failed, homepageTime)
	l.Infof("[RPC] [5-6/6] 并行同步完成, 耗时=%v", parallelTime)

	totalTime := time.Since(startTime)
	l.Infof("[RPC] ========== 同步完成 ==========")
	l.Infof("[RPC] [汇总] 分站: %s | 分类(总:%d/成:%d/失:%d/耗时:%v) | 供应商(总:%d/成:%d/失:%d/耗时:%v) | 渠道(总:%d/成:%d/失:%d/耗时:%v) | 游戏(总:%d/成:%d/失:%d/耗时:%v) | 标签(总:%d/成:%d/失:%d/耗时:%v) | 首页(总:%d/成:%d/失:%d/耗时:%v) | 总耗时: %v",
		opCode,
		resp.CategoryStat.Total, resp.CategoryStat.Success, resp.CategoryStat.Failed, categoryTime,
		resp.ProviderStat.Total, resp.ProviderStat.Success, resp.ProviderStat.Failed, providerTime,
		resp.ChannelStat.Total, resp.ChannelStat.Success, resp.ChannelStat.Failed, channelTime,
		resp.GameStat.Total, resp.GameStat.Success, resp.GameStat.Failed, gameTime,
		resp.TagStat.Total, resp.TagStat.Success, resp.TagStat.Failed, tagTime,
		resp.HomepageLayoutStat.Total, resp.HomepageLayoutStat.Success, resp.HomepageLayoutStat.Failed, homepageTime,
		totalTime,
	)
	return &operator_game.SyncPublishedDataResp{
		Success: true,
		Message: "同步完成",
	}, nil
}

// 同步游戏分类
func (l *SyncPublishedDataLogic) syncPublishedGameCategory(ctx context.Context) (*operator_game.SyncStatistic, error) {
	stat := &operator_game.SyncStatistic{}
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	l.Infof("[分类同步] 开始同步分站 %s 的游戏分类", opCode)

	// 调用platform-game RPC获取已发布的游戏分类
	pageSize := int32(1000)
	page := int32(1)
	var allItems []*pg.PublishedGameCategoryInfo

	for {
		req := &pg.GetPublishedGameCategoryListRequest{
			OperatorCode: opCode,
			Page:         page,
			PageSize:     pageSize,
		}

		categoryResp, err := l.svcCtx.PlatformGameGrpcClient.GetGameCategoryServiceClient().GetPublishedGameCategoryList(ctx, req)
		if err != nil {
			l.Errorf("[分类同步] 获取分类列表失败: %v", err)
			return stat, fmt.Errorf("获取已发布游戏分类列表失败: %w", err)
		}

		l.Debugf("[分类同步] 第%d页获取分类 %d 条, 总计 %d 条", page, len(categoryResp.Items), categoryResp.Total)
		allItems = append(allItems, categoryResp.Items...)

		if int64(page*pageSize) >= categoryResp.Total {
			break
		}
		page++
	}

	stat.Total = int64(len(allItems))
	l.Infof("[分类同步] 共获取 %d 个分类", stat.Total)

	// 收集返回的分类编码
	publishedCategoryCodeSet := make(map[string]bool)
	for _, item := range allItems {
		publishedCategoryCodeSet[item.CategoryCode] = true
	}
	l.Debugf("[分类同步] 已发布的分类编码集合: %v", publishedCategoryCodeSet)

	// 同步到数据库
	l.Infof("[分类同步] 开始同步 %d 个分类到数据库", len(allItems))
	concurrency := 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range allItems {
		wg.Add(1)
		sem <- struct{}{}

		go func(item *pg.PublishedGameCategoryInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			_, err := l.svcCtx.DAOManager.GameCategory.GetOrUpdateGameCategory(ctx, item.CategoryCode, item.Name, item.NameI18N, item.SortNo, int64(item.Status))
			if err != nil {
				l.Errorf("[分类同步] 同步分类失败: code=%s, err=%v", item.CategoryCode, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[分类同步] 成功同步分类: code=%s", item.CategoryCode)
			mu.Lock()
			stat.Success++
			mu.Unlock()
		}(item)
	}

	wg.Wait()

	// 删除不在发布列表中的分类
	l.Infof("[分类同步] 准备删除不存在的分类")
	deleteCount, err := l.svcCtx.DAOManager.GameCategory.DeleteGameCategoryNotIn(ctx, publishedCategoryCodeSet)
	if err != nil {
		l.Errorf("[分类同步] 删除过期分类失败: %v", err)
	} else if deleteCount > 0 {
		l.Infof("[分类同步] 已删除 %d 个过期分类", deleteCount)
	}

	l.Infof("[分类同步] 完成, 成功: %d, 失败: %d, 已删除: %d", stat.Success, stat.Failed, deleteCount)

	return stat, nil
}

// 同步游戏供应商
func (l *SyncPublishedDataLogic) syncPublishedGameProvider(ctx context.Context) (*operator_game.SyncStatistic, error) {
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	stat := &operator_game.SyncStatistic{}
	l.Infof("[供应商同步] 开始同步分站 %s 的游戏供应商", opCode)
	// 调用platform-game RPC获取已发布的游戏供应商
	pageSize := int32(1000)
	page := int32(1)
	var allItems []*pg.PublishedGameProviderInfo

	for {
		req := &pg.GetPublishedGameProviderListRequest{
			OperatorCode: opCode,
			Page:         page,
			PageSize:     pageSize,
		}

		providerResp, err := l.svcCtx.PlatformGameGrpcClient.GetGameProviderServiceClient().GetPublishedGameProviderList(ctx, req)
		if err != nil {
			l.Errorf("[供应商同步] 获取供应商列表失败: %v", err)
			return stat, fmt.Errorf("获取已发布游戏供应商列表失败: %w", err)
		}

		l.Debugf("[供应商同步] 第%d页获取供应商 %d 条, 总计 %d 条", page, len(providerResp.Items), providerResp.Total)
		allItems = append(allItems, providerResp.Items...)

		if int64(page*pageSize) >= providerResp.Total {
			break
		}
		page++
	}

	stat.Total = int64(len(allItems))
	l.Infof("[供应商同步] 共获取 %d 个供应商", stat.Total)

	// 收集返回的供应商编码
	publishedProviderCodeSet := make(map[string]bool)
	for _, item := range allItems {
		publishedProviderCodeSet[item.ProviderCode] = true
	}
	l.Debugf("[供应商同步] 已发布的供应商编码集合: %v", publishedProviderCodeSet)

	// 同步到数据库
	l.Infof("[供应商同步] 开始同步 %d 个供应商到数据库", len(allItems))
	concurrency := 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range allItems {
		wg.Add(1)
		sem <- struct{}{}

		go func(item *pg.PublishedGameProviderInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			operatorSettings := &operator_game.GameProviderSettings{
				AllowedCountries: []string{},
				BlockedCountries: []string{},
			}
			if item.Settings != nil {
				operatorSettings.AllowedCountries = item.Settings.AllowedCountries
				operatorSettings.BlockedCountries = item.Settings.BlockedCountries
			}
			_, err := l.svcCtx.DAOManager.GameProvider.GetOrUpdateGameProvider(ctx, item.ProviderCode, item.ChannelCode, item.Name, &item.LogoUrl, item.SortNo, int64(item.Status), item.Abbreviation, operatorSettings)
			if err != nil {
				l.Errorf("[供应商同步] 同步供应商失败: code=%s, err=%v", item.ProviderCode, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[供应商同步] 成功同步供应商: code=%s", item.ProviderCode)
			mu.Lock()
			stat.Success++
			mu.Unlock()
		}(item)
	}

	wg.Wait()

	// 删除不在发布列表中的供应商
	l.Infof("[供应商同步] 准备删除不存在的供应商")
	deleteCount, err := l.svcCtx.DAOManager.GameProvider.DeleteGameProviderNotIn(ctx, publishedProviderCodeSet)
	if err != nil {
		l.Errorf("[供应商同步] 删除过期供应商失败: %v", err)
	} else if deleteCount > 0 {
		l.Infof("[供应商同步] 已删除 %d 个过期供应商", deleteCount)
	}

	l.Infof("[供应商同步] 完成, 成功: %d, 失败: %d, 已删除: %d", stat.Success, stat.Failed, deleteCount)

	return stat, nil
}

// 同步游戏渠道
func (l *SyncPublishedDataLogic) syncPublishedGameChannel(ctx context.Context) (*operator_game.SyncStatistic, error) {
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	stat := &operator_game.SyncStatistic{}
	l.Infof("[渠道同步] 开始同步分站 %s 的游戏渠道", opCode)

	// 调用platform-game RPC获取已发布的游戏渠道
	pageSize := int32(1000)
	page := int32(1)
	var allItems []*pg.PublishedGameChannelInfo

	for {
		req := &pg.GetPublishedGameChannelListRequest{
			OperatorCode: opCode,
			Page:         page,
			PageSize:     pageSize,
		}

		channelResp, err := l.svcCtx.PlatformGameGrpcClient.GetGameChannelServiceClient().GetPublishedGameChannelList(ctx, req)
		if err != nil {
			l.Errorf("[渠道同步] 获取渠道列表失败: %v", err)
			return stat, fmt.Errorf("获取已发布游戏渠道列表失败: %w", err)
		}

		l.Debugf("[渠道同步] 第%d页获取渠道 %d 条, 总计 %d 条", page, len(channelResp.Items), channelResp.Total)
		allItems = append(allItems, channelResp.Items...)

		if int64(page*pageSize) >= channelResp.Total {
			break
		}
		page++
	}

	stat.Total = int64(len(allItems))
	l.Infof("[渠道同步] 共获取 %d 个渠道", stat.Total)

	// 收集返回的渠道编码
	publishedChannelCodeSet := make(map[string]bool)
	for _, item := range allItems {
		publishedChannelCodeSet[item.ChannelCode] = true
	}
	l.Debugf("[渠道同步] 已发布的渠道编码集合: %v", publishedChannelCodeSet)

	// 同步到数据库
	l.Infof("[渠道同步] 开始同步 %d 个渠道到数据库", len(allItems))
	concurrency := 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range allItems {
		wg.Add(1)
		sem <- struct{}{}

		go func(item *pg.PublishedGameChannelInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			_, err := l.svcCtx.DAOManager.GameChannel.GetOrUpdateGameChannel(ctx, item.ChannelCode, item.Name, item.SortNo, item.LoadType, int64(item.Status), item.CategoryCodeList)
			if err != nil {
				l.Errorf("[渠道同步] 同步渠道失败: code=%s, err=%v", item.ChannelCode, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[渠道同步] 成功同步渠道: code=%s", item.ChannelCode)
			mu.Lock()
			stat.Success++
			mu.Unlock()
		}(item)
	}

	wg.Wait()

	// 删除不在发布列表中的渠道
	l.Infof("[渠道同步] 准备删除不存在的渠道")
	deleteCount, err := l.svcCtx.DAOManager.GameChannel.DeleteGameChannelNotIn(ctx, publishedChannelCodeSet)
	if err != nil {
		l.Errorf("[渠道同步] 删除过期渠道失败: %v", err)
	} else if deleteCount > 0 {
		l.Infof("[渠道同步] 已删除 %d 个过期渠道", deleteCount)
	}

	l.Infof("[渠道同步] 完成, 成功: %d, 失败: %d, 已删除: %d", stat.Success, stat.Failed, deleteCount)

	return stat, nil
}

// 同步游戏
func (l *SyncPublishedDataLogic) syncPublishedGame(ctx context.Context) (*operator_game.SyncStatistic, error) {
	stat := &operator_game.SyncStatistic{}
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	l.Infof("[游戏同步] 开始同步分站 %s 的游戏", opCode)

	startTime := time.Now()

	// 步骤1: 调用platform-game RPC获取已发布的游戏
	l.Infof("[游戏同步] [步骤1] 开始获取已发布游戏列表...")
	step1Start := time.Now()

	pageSize := int32(1000)
	page := int32(1)
	var allItems []*pg.PublishedGameInfo

	for {
		req := &pg.GetPublishedGameListRequest{
			OperatorCode: opCode,
			Page:         page,
			PageSize:     pageSize,
		}

		gameResp, err := l.svcCtx.PlatformGameGrpcClient.GetGameServiceClient().GetPublishedGameList(ctx, req)
		if err != nil {
			l.Errorf("[游戏同步] 获取游戏列表失败: %v", err)
			return stat, fmt.Errorf("获取已发布游戏列表失败: %w", err)
		}

		l.Debugf("[游戏同步] 第%d页获取游戏 %d 条, 总计 %d 条", page, len(gameResp.GameItems), gameResp.Total)

		allItems = append(allItems, gameResp.GameItems...)
		if int64(page*pageSize) >= gameResp.Total {
			break
		}
		page++
	}

	stat.Total = int64(len(allItems))
	l.Infof("[游戏同步] [步骤1完成] 共获取 %d 个游戏, 耗时: %v", stat.Total, time.Since(step1Start))

	// 步骤2: 收集返回的游戏编码
	l.Infof("[游戏同步] [步骤2] 开始收集游戏编码集合...")
	step2Start := time.Now()

	publishedGameCodeSet := make(map[string]bool)
	for _, item := range allItems {
		publishedGameCodeSet[item.GameCode] = true
	}
	l.Debugf("[游戏同步] 已发布的游戏编码集合(前100个): %v", func() []string {
		var codes []string
		for k := range publishedGameCodeSet {
			codes = append(codes, k)
			if len(codes) >= 100 {
				break
			}
		}
		return codes
	}())
	l.Infof("[游戏同步] [步骤2完成] 已收集 %d 个游戏编码, 耗时: %v", len(publishedGameCodeSet), time.Since(step2Start))

	// 步骤3: 并发同步游戏到数据库
	l.Infof("[游戏同步] [步骤3] 开始并发同步 %d 个游戏到数据库(并发数: 10)...", len(allItems))
	step3Start := time.Now()

	concurrency := 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range allItems {
		wg.Add(1)
		sem <- struct{}{}

		go func(item *pg.PublishedGameInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			name := item.Name
			imageURL := item.ImageUrl
			tagList := make([]*operator_game.GameTag, 0, len(item.TagList))
			for _, tag := range item.TagList {
				tagList = append(tagList, &operator_game.GameTag{
					Id:       tag.Id,
					Name:     tag.Name,
					NameI18N: tag.NameI18N,
				})
			}

			_, err := l.svcCtx.DAOManager.Game.GetOrUpdateGame(ctx, item.GameCode, item.ProviderKey, item.CategoryCode, item.ProviderCode, item.ChannelCode,
				&name, &imageURL, item.SortNo, item.SupportsEmbed, item.SupportsRedirect, int64(item.Status), item.CurrencyCodeList, tagList)
			if err != nil {
				l.Errorf("[游戏同步] 同步游戏失败: code=%s, err=%v", item.GameCode, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[游戏同步] 成功同步游戏: code=%s", item.GameCode)
			mu.Lock()
			stat.Success++
			mu.Unlock()
		}(item)
	}

	wg.Wait()
	l.Infof("[游戏同步] [步骤3完成] 并发同步完成, 成功: %d, 失败: %d, 耗时: %v", stat.Success, stat.Failed, time.Since(step3Start))

	// 步骤4: 删除不在发布列表中的游戏
	l.Infof("[游戏同步] [步骤4] 开始删除不存在的游戏...")
	step4Start := time.Now()

	deleteCount, err := l.svcCtx.DAOManager.Game.DeleteGameNotIn(ctx, publishedGameCodeSet)
	if err != nil {
		l.Errorf("[游戏同步] 删除过期游戏失败: %v", err)
	} else if deleteCount > 0 {
		l.Infof("[游戏同步] [步骤4完成] 已删除 %d 个过期游戏, 耗时: %v", deleteCount, time.Since(step4Start))
	} else {
		l.Infof("[游戏同步] [步骤4完成] 没有需要删除的游戏, 耗时: %v", time.Since(step4Start))
	}

	totalTime := time.Since(startTime)
	l.Infof("[游戏同步] 完成, 总计: %d, 成功: %d, 失败: %d, 已删除: %d, 总耗时: %v", stat.Total, stat.Success, stat.Failed, deleteCount, totalTime)
	return stat, nil
}

// 同步游戏标签
func (l *SyncPublishedDataLogic) syncPublishedGameTag(ctx context.Context) (*operator_game.SyncStatistic, error) {
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	stat := &operator_game.SyncStatistic{}
	l.Infof("[游戏标签同步] 开始同步分站 %s 的游戏标签", opCode)

	tagResp, err := l.svcCtx.PlatformGameGrpcClient.GetGameTagServiceClient().GetPublishedGameTagList(ctx, nil)
	if err != nil {
		l.Errorf("[游戏标签同步] 获取游戏标签列表失败: %v", err)
		return stat, fmt.Errorf("获取已发布游戏标签列表失败: %w", err)
	}
	allItems := tagResp.Items

	stat.Total = int64(len(allItems))
	l.Infof("[游戏标签同步] 共获取 %d 个游戏标签", stat.Total)

	// 同步到数据库
	l.Infof("[游戏标签同步] 开始同步 %d 个游戏标签到数据库", len(allItems))
	concurrency := 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range allItems {
		wg.Add(1)
		sem <- struct{}{}

		go func(item *pg.PublishedGameTagInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			_, err := l.svcCtx.DAOManager.GameTag.GetOrUpdateGameTag(ctx, item.Id, item.Name, item.NameI18N, int64(item.Status), item.SortNo, item.MatchKeywords)
			if err != nil {
				l.Errorf("[游戏标签同步] 同步游戏标签失败: id=%d, err=%v", item.Id, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[游戏标签同步] 成功同步游戏标签: id=%d", item.Id)
			mu.Lock()
			stat.Success++
			mu.Unlock()
		}(item)
	}

	wg.Wait()

	return stat, nil
}

// 同步首页版面
func (l *SyncPublishedDataLogic) syncPublishedGameHomepageLayout(ctx context.Context) (*operator_game.SyncStatistic, error) {
	opCode := ctxdata.OperatorCodeFromCtx(ctx)
	stat := &operator_game.SyncStatistic{}
	l.Infof("[首页版面同步] 开始同步分站 %s 的首页版面", opCode)

	homepageLayoutResp, err := l.svcCtx.PlatformGameGrpcClient.GetGameHomepageLayoutServiceClient().GetPublishedGameHomepageLayoutList(ctx, nil)
	if err != nil {
		l.Errorf("[首页版面同步] 获取首页版面列表失败: %v", err)
		return stat, fmt.Errorf("获取已发布首页版面列表失败: %w", err)
	}
	allItems := homepageLayoutResp.Items

	stat.Total = int64(len(allItems))
	l.Infof("[首页版面同步] 共获取 %d 个首页版面", stat.Total)

	// 收集返回的渠道编码
	publishedCodeSet := make(map[string]bool)
	for _, item := range allItems {
		publishedCodeSet[item.Code] = true
	}
	l.Debugf("[首页版面同步] 已发布的首页版面编码集合: %v", publishedCodeSet)

	// 同步到数据库
	l.Infof("[首页版面同步] 开始同步 %d 个首页版面到数据库", len(allItems))
	concurrency := 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range allItems {
		wg.Add(1)
		sem <- struct{}{}

		go func(item *pg.PublishedGameHomepageLayoutInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			sectionsStr := item.Sections
			var sections []*operator_game.Section
			err := json.Unmarshal([]byte(sectionsStr), &sections)
			if err != nil {
				l.Errorf("[首页版面同步] 解析 sections JSON 失败: code=%s, err=%v", item.Code, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[首页版面同步] sections JSON: %s", sectionsStr)
			err = l.svcCtx.DAOManager.GameHomepageLayout.GetOrUpdateGameHomepageLayout(ctx, item.Code, int64(item.Status), sections)
			if err != nil {
				l.Errorf("[首页版面同步] 同步首页版面失败: code=%s, err=%v", item.Code, err)
				mu.Lock()
				stat.Failed++
				mu.Unlock()
				return
			}
			l.Debugf("[首页版面同步] 成功同步首页版面: code=%s", item.Code)
			mu.Lock()
			stat.Success++
			mu.Unlock()
		}(item)
	}

	wg.Wait()

	// 删除不在发布列表中的游戏
	l.Infof("[游戏同步] 准备删除不存在的游戏")
	deleteCount, err := l.svcCtx.DAOManager.GameHomepageLayout.DeleteGameNotIn(ctx, publishedCodeSet)
	if err != nil {
		l.Errorf("[游戏同步] 删除过期游戏失败: %v", err)
	} else if deleteCount > 0 {
		l.Infof("[游戏同步] 已删除 %d 个过期游戏", deleteCount)
	}

	l.Infof("[首页版面同步] 完成, 成功: %d, 失败: %d", stat.Success, stat.Failed)

	return stat, nil
}
