package gametagservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type AutoMatchGameTagLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewAutoMatchGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AutoMatchGameTagLogic {
	return &AutoMatchGameTagLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 游戏标签自动匹配（从游戏厂商网关获取原始数据，清洗后与标签库匹配）
func (l *AutoMatchGameTagLogic) AutoMatchGameTag(in *platform_game.AutoMatchGameTagRequest) (*platform_game.AutoMatchGameTagResponse, error) {
	return nil, nil
	// l.Infof("[AutoMatchGameTag] 开始自动匹配: venID=%d, afterID=%d, limit=%d", in.VenId, in.AfterId, in.Limit)

	// // 验证参数
	// if in.Limit <= 0 || in.Limit > 200 {
	// 	in.Limit = 200
	// }

	// // 1. 从 gateway 获取原始数据
	// rawRows, err := l.fetchVendorRawRows(in.VenId, in.AfterId, in.Limit)
	// if err != nil {
	// 	l.Errorf("[AutoMatchGameTag] 获取原始数据失败: %v", err)
	// 	return &platform_game.AutoMatchGameTagResponse{
	// 		Code:    500,
	// 		Message: fmt.Sprintf("failed to fetch raw data: %v", err),
	// 	}, nil
	// }

	// if len(rawRows) == 0 {
	// 	l.Infof("[AutoMatchGameTag] 没有更多数据")
	// 	return &platform_game.AutoMatchGameTagResponse{
	// 		Code:    0,
	// 		Message: "success",
	// 		Stats: &platform_game.AutoMatchGameTagStats{
	// 			TotalRows: 0,
	// 		},
	// 		Done:        true,
	// 		NextAfterId: in.AfterId,
	// 	}, nil
	// }

	// l.Infof("[AutoMatchGameTag] 获取原始数据: %d 行", len(rawRows))

	// // 2. 读取所有正常状态的标签
	// tags, err := l.fetchActiveTags()
	// if err != nil {
	// 	l.Errorf("[AutoMatchGameTag] 读取标签失败: %v", err)
	// 	return &platform_game.AutoMatchGameTagResponse{
	// 		Code:    500,
	// 		Message: fmt.Sprintf("failed to fetch tags: %v", err),
	// 	}, nil
	// }

	// l.Infof("[AutoMatchGameTag] 读取标签: %d 个", len(tags))

	// // 3. 读取所有分类
	// categories, err := l.fetchAllCategories()
	// if err != nil {
	// 	l.Errorf("[AutoMatchGameTag] 读取分类失败: %v", err)
	// 	return &platform_game.AutoMatchGameTagResponse{
	// 		Code:    500,
	// 		Message: fmt.Sprintf("failed to fetch categories: %v", err),
	// 	}, nil
	// }

	// l.Infof("[AutoMatchGameTag] 读取分类: %d 个", len(categories))

	// // 4. 获取本页涉及的所有 ven_id，一次查出游戏表，建索引
	// gameIndex, err := l.buildGameIndex(rawRows)
	// if err != nil {
	// 	l.Errorf("[AutoMatchGameTag] 构建游戏索引失败: %v", err)
	// 	return &platform_game.AutoMatchGameTagResponse{
	// 		Code:    500,
	// 		Message: fmt.Sprintf("failed to build game index: %v", err),
	// 	}, nil
	// }

	// l.Infof("[AutoMatchGameTag] 构建游戏索引: %d 个游戏", len(gameIndex))

	// // 5. 处理每一行数据
	// stats := &platform_game.AutoMatchGameTagStats{
	// 	TotalRows: int64(len(rawRows)),
	// }

	// for _, row := range rawRows {
	// 	// 清洗原始数据
	// 	cleaned := CleanRawRow(row.RawJson)

	// 	// 生成 tokens
	// 	tokens := l.generateTokens(cleaned)

	// 	// 按 (ven_id, ven_key) 找游戏
	// 	key := fmt.Sprintf("%d|%s", row.VenId, row.VenKey)
	// 	gameEntity, exists := gameIndex[key]
	// 	if !exists {
	// 		stats.UnlinkedCount++
	// 		continue
	// 	}

	// 	stats.MatchedCount++

	// 	// 匹配标签
	// 	tagIDs := l.matchTags(tokens, tags, categories, gameEntity.CategoryId)

	// 	if len(tagIDs) == 0 {
	// 		stats.NoCategoryTag++
	// 		continue
	// 	}

	// 	// 保存匹配结果
	// 	added, err := l.applyTagsToGame(gameEntity.ID, tagIDs)
	// 	if err != nil {
	// 		l.Errorf("[AutoMatchGameTag] 应用标签失败: gameID=%d, %v", gameEntity.ID, err)
	// 		continue
	// 	}

	// 	stats.AddedTagsCount += int64(added)
	// }

	// // 6. 确定下一页游标和是否完成
	// nextAfterId := rawRows[len(rawRows)-1].Id
	// done := len(rawRows) < int(in.Limit)

	// l.Infof("[AutoMatchGameTag] 匹配完成: matched=%d, unlinked=%d, next_id=%d, done=%v",
	// 	stats.MatchedCount, stats.UnlinkedCount, nextAfterId, done)

	// return &platform_game.AutoMatchGameTagResponse{
	// 	Code:        0,
	// 	Message:     "success",
	// 	Stats:       stats,
	// 	NextAfterId: nextAfterId,
	// 	Done:        done,
	// }, nil
}

// // fetchVendorRawRows 从 gateway 获取原始游戏数据
// func (l *AutoMatchGameTagLogic) fetchVendorRawRows(venID int64, afterID int64, limit int32) ([]*vendorgameservice.VendorRawRow, error) {
// 	if l.svcCtx.GameVendorGatewayClient == nil {
// 		return nil, fmt.Errorf("game vendor gateway client not configured")
// 	}

// 	req := &game.GetVendorRawRequest{
// 		AfterId: afterID,
// 		Limit:   limit,
// 		VenId:   venID,
// 	}

// 	resp, err := l.svcCtx.GameVendorGatewayClient.GetVendorRaw(l.ctx, req)
// 	if err != nil {
// 		return nil, err
// 	}

// 	if resp.Code != 0 {
// 		return nil, fmt.Errorf("gateway error: code=%d, msg=%s", resp.Code, resp.Msg)
// 	}

// 	return resp.Rows, nil
// }

// // fetchActiveTags 读取所有正常状态的标签
// func (l *AutoMatchGameTagLogic) fetchActiveTags() ([]*ent.GameTag, error) {
// 	return l.svcCtx.DB.GameTag.Query().
// 		Where(gametag.StatusEQ(1)). // 1=正常
// 		All(l.ctx)
// }

// // fetchAllCategories 读取所有分类
// func (l *AutoMatchGameTagLogic) fetchAllCategories() ([]*ent.GameCategory, error) {
// 	return l.svcCtx.DB.GameCategory.Query().All(l.ctx)
// }

// // buildGameIndex 构建游戏索引 (ven_id|ven_key -> Game)
// func (l *AutoMatchGameTagLogic) buildGameIndex(rows []*game.VendorRawRow) (map[string]*ent.Game, error) {
// 	// 提取本页所有的 ven_id
// 	venIDSet := make(map[int64]bool)
// 	for _, row := range rows {
// 		venIDSet[row.VenId] = true
// 	}

// 	var venIDs []int64
// 	for venID := range venIDSet {
// 		venIDs = append(venIDs, venID)
// 	}

// 	if len(venIDs) == 0 {
// 		return map[string]*ent.Game{}, nil
// 	}

// 	// 一次查出所有游戏
// 	games, err := l.svcCtx.DB.Game.Query().
// 		Where(game.ProviderCodeIn(venIDs...)).
// 		All(l.ctx)
// 	if err != nil {
// 		return nil, err
// 	}

// 	// 建索引
// 	index := make(map[string]*ent.Game)
// 	for _, g := range games {
// 		key := fmt.Sprintf("%d|%s", g.VenID, g.VenKey)
// 		index[key] = g
// 	}

// 	return index, nil
// }

// // generateTokens 生成匹配 tokens
// func (l *AutoMatchGameTagLogic) generateTokens(cleaned *CleanedGameData) []string {
// 	var tokens []string

// 	// 从 features, tags, game_type, volatility 中提取
// 	if cleaned.GameType != "" {
// 		token := NormalizeToken(cleaned.GameType)
// 		if token != "" {
// 			tokens = append(tokens, token)
// 		}
// 	}

// 	for _, feature := range cleaned.Features {
// 		token := NormalizeToken(feature)
// 		if token != "" {
// 			tokens = append(tokens, token)
// 		}
// 	}

// 	for _, tag := range cleaned.Tags {
// 		token := NormalizeToken(tag)
// 		if token != "" {
// 			tokens = append(tokens, token)
// 		}
// 	}

// 	if cleaned.Volatility != "" {
// 		token := NormalizeToken(cleaned.Volatility)
// 		if token != "" {
// 			tokens = append(tokens, token)
// 		}
// 	}

// 	return removeDuplicates(tokens)
// }

// // matchTags 匹配标签
// func (l *AutoMatchGameTagLogic) matchTags(tokens []string, allTags []*ent.GameTag, categories []*ent.GameCategory, gameCategoryID int64) []int64 {
// 	var matchedTagIDs []int64

// 	// 先查找分类标签
// 	var categoryTag *ent.GameTag
// 	if gameCategoryID > 0 {
// 		gameCategory := l.findCategoryByID(categories, gameCategoryID)
// 		if gameCategory != nil {
// 			// 寻找名称匹配的标签
// 			for _, tag := range allTags {
// 				if l.isCategoryTag(tag, gameCategory) {
// 					categoryTag = tag
// 					matchedTagIDs = append(matchedTagIDs, tag.ID)
// 					break
// 				}
// 			}
// 		}
// 	}

// 	// 确定游戏分类代码，检查是否为 GM/SL
// 	isGMorSL := false
// 	gameCategory := l.findCategoryByID(categories, gameCategoryID)
// 	if gameCategory != nil {
// 		code := strings.ToUpper(gameCategory.Code)
// 		isGMorSL = code == "GM" || code == "SL"
// 	}

// 	// 如果是 GM/SL，继续匹配其他标签；否则只返回分类标签
// 	if !isGMorSL {
// 		return matchedTagIDs
// 	}

// 	// 匹配其他标签（除去分类标签）
// 	for _, tag := range allTags {
// 		if categoryTag != nil && tag.ID == categoryTag.ID {
// 			continue // 跳过分类标签
// 		}

// 		if l.matchTagByKeywords(tag, tokens) {
// 			matchedTagIDs = append(matchedTagIDs, tag.ID)
// 		}
// 	}

// 	return matchedTagIDs
// }

// // isCategoryTag 检查标签是否为分类标签
// func (l *AutoMatchGameTagLogic) isCategoryTag(tag *ent.GameTag, category *ent.GameCategory) bool {
// 	// 标签名 == 分类名（标准化比较）
// 	tagName := NormalizeToken(tag.Name)
// 	categoryName := NormalizeToken(category.Name)

// 	return tagName != "" && categoryName != "" && tagName == categoryName
// }

// // matchTagByKeywords 按关键词匹配标签
// func (l *AutoMatchGameTagLogic) matchTagByKeywords(tag *ent.GameTag, tokens []string) bool {
// 	var keywords []string

// 	// 获取 match_keywords 或 name + names
// 	if tag.MatchKeywords != nil && len(tag.MatchKeywords) > 0 {
// 		keywords = tag.MatchKeywords
// 	} else {
// 		// 从 name 和 names 中提取关键词
// 		if tag.Name != "" {
// 			keywords = append(keywords, tag.Name)
// 		}
// 	}

// 	// 命中 = 任一 keyword == 任一 token（完全相等）
// 	for _, keyword := range keywords {
// 		normalizedKeyword := NormalizeToken(keyword)
// 		if normalizedKeyword == "" {
// 			continue
// 		}

// 		for _, token := range tokens {
// 			if normalizedKeyword == token {
// 				return true
// 			}
// 		}
// 	}

// 	return false
// }

// // findCategoryByID 通过 ID 查找分类
// func (l *AutoMatchGameTagLogic) findCategoryByID(categories []*ent.GameCategory, id int64) *ent.GameCategory {
// 	for _, cat := range categories {
// 		if cat.ID == id {
// 			return cat
// 		}
// 	}
// 	return nil
// }

// // applyTagsToGame 应用标签到游戏
// func (l *AutoMatchGameTagLogic) applyTagsToGame(gameID int64, tagIDs []int64) (int, error) {
// 	if len(tagIDs) == 0 {
// 		return 0, nil
// 	}

// 	// 查询当前游戏的标签
// 	gameEntity, err := l.svcCtx.DB.Game.Get(l.ctx, gameID)
// 	if err != nil {
// 		return 0, err
// 	}

// 	// 合并新标签（避免重复）
// 	existingTagIDs := gameEntity.TagIds
// 	var existingSet map[int64]bool
// 	if existingTagIDs != nil {
// 		existingSet = make(map[int64]bool)
// 		for _, id := range existingTagIDs {
// 			existingSet[id] = true
// 		}
// 	} else {
// 		existingSet = make(map[int64]bool)
// 	}

// 	addedCount := 0
// 	for _, tagID := range tagIDs {
// 		if !existingSet[tagID] {
// 			existingSet[tagID] = true
// 			addedCount++
// 		}
// 	}

// 	if addedCount == 0 {
// 		return 0, nil
// 	}

// 	// 更新游戏标签
// 	var allTagIDs []int64
// 	for tagID := range existingSet {
// 		allTagIDs = append(allTagIDs, tagID)
// 	}

// 	_, err = l.svcCtx.DB.Game.UpdateOneID(gameID).SetTagIds(allTagIDs).Save(l.ctx)
// 	return addedCount, err
// }
