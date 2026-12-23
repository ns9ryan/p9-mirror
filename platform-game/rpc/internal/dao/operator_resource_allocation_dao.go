package dao

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/ent/operatorgameallocation"
)

type OperatorResourceAllocationDAO struct {
	db *ent.Client
}

func NewOperatorResourceAllocationDAO(db *ent.Client) *OperatorResourceAllocationDAO {
	return &OperatorResourceAllocationDAO{
		db: db,
	}
}

// GetByOperatorCodeAndTypeAndCode 获取单个资源分配
func (d *OperatorResourceAllocationDAO) GetByOperatorCodeAndTypeAndCode(ctx context.Context, operatorCode, resourceType, code string) (*ent.OperatorGameAllocation, error) {
	return d.db.OperatorGameAllocation.Query().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
			operatorgameallocation.CodeEQ(code),
		).
		Only(ctx)
}

// FindByOperatorCodeAndType 获取指定分站和类型的所有资源分配
func (d *OperatorResourceAllocationDAO) FindByOperatorCodeAndType(ctx context.Context, operatorCode, resourceType string) ([]*ent.OperatorGameAllocation, error) {
	return d.db.OperatorGameAllocation.Query().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
		).
		All(ctx)
}

// FindByOperatorCodeAndTypeWithPagination 获取指定分站和类型的资源分配（带分页）
func (d *OperatorResourceAllocationDAO) FindByOperatorCodeAndTypeWithPagination(ctx context.Context, operatorCode, resourceType, code string, offset, limit int64) ([]*ent.OperatorGameAllocation, int, error) {
	query := d.db.OperatorGameAllocation.Query().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
		)

	if code != "" {
		query = query.Where(operatorgameallocation.CodeEQ(code))
	}

	// 获取总数
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count failed: %w", err)
	}

	// 获取分页数据
	records, err := query.
		Order(operatorgameallocation.ByCreatedAt()).
		Offset(int(offset)).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("query failed: %w", err)
	}

	return records, total, nil
}

// FindCodesByOperatorCodeAndType 获取指定分站和类型的所有 code 列表
func (d *OperatorResourceAllocationDAO) FindCodesByOperatorCodeAndType(ctx context.Context, operatorCode, resourceType string) ([]string, error) {
	records, err := d.db.OperatorGameAllocation.Query().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	codes := make([]string, 0, len(records))
	for _, record := range records {
		codes = append(codes, record.Code)
	}
	return codes, nil
}

// FindCodesByOperatorCodeAndTypeByCodes 检查指定 codes 是否在指定分站和类型中
func (d *OperatorResourceAllocationDAO) FindCodesByOperatorCodeAndTypeByCodes(ctx context.Context, operatorCode, resourceType string, codes []string) (map[string]bool, error) {
	if len(codes) == 0 {
		return map[string]bool{}, nil
	}

	records, err := d.db.OperatorGameAllocation.Query().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
			operatorgameallocation.CodeIn(codes...),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}

	codeMap := make(map[string]bool)
	for _, code := range codes {
		codeMap[code] = false
	}
	for _, record := range records {
		codeMap[record.Code] = true
	}
	return codeMap, nil
}

// Create 创建资源分配
func (d *OperatorResourceAllocationDAO) Create(ctx context.Context, operatorCode, resourceType, code, name string, status int16) (*ent.OperatorGameAllocation, error) {
	return d.db.OperatorGameAllocation.Create().
		SetOperatorCode(operatorCode).
		SetType(resourceType).
		SetCode(code).
		SetName(name).
		SetStatus(status).
		Save(ctx)
}

// Update 更新资源分配
func (d *OperatorResourceAllocationDAO) Update(ctx context.Context, id int64, status int16) (*ent.OperatorGameAllocation, error) {
	return d.db.OperatorGameAllocation.UpdateOneID(id).
		SetStatus(status).
		Save(ctx)
}

// Delete 删除资源分配
func (d *OperatorResourceAllocationDAO) Delete(ctx context.Context, id int64) error {
	return d.db.OperatorGameAllocation.DeleteOneID(id).Exec(ctx)
}

// DeleteByOperatorCodeAndTypeAndCode 删除指定的资源分配
func (d *OperatorResourceAllocationDAO) DeleteByOperatorCodeAndTypeAndCode(ctx context.Context, operatorCode, resourceType, code string) error {
	_, err := d.db.OperatorGameAllocation.Delete().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
			operatorgameallocation.CodeEQ(code),
		).
		Exec(ctx)
	return err
}

// 旧接口，后续删除
func (d *OperatorResourceAllocationDAO) BatchUpdateStatus(ctx context.Context, ids []int64, status int16) (int, error) {
	return 0, nil
}

// BatchUpdateStatus 批量更新状态
func (d *OperatorResourceAllocationDAO) BatchUpdateResourceStatus(ctx context.Context, operatorCode, resourceType string, codes []string, status int16) (int, error) {
	if len(codes) == 0 {
		return 0, nil
	}

	return d.db.OperatorGameAllocation.Update().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
			operatorgameallocation.CodeIn(codes...),
		).
		SetStatus(status).
		Save(ctx)
}

// DeleteByOperatorCode 删除指定 operator_code 的所有资源分配
func (d *OperatorResourceAllocationDAO) DeleteByOperatorCode(ctx context.Context, operatorCode string) (int, error) {
	return d.db.OperatorGameAllocation.Delete().
		Where(operatorgameallocation.OperatorCodeEQ(operatorCode)).
		Exec(ctx)
}

// CountByOperatorCodeAndType 统计指定 operator_code 和 type 的资源分配数量
func (d *OperatorResourceAllocationDAO) CountByOperatorCodeAndType(ctx context.Context, operatorCode, resourceType string) (int, error) {
	return d.db.OperatorGameAllocation.Query().
		Where(
			operatorgameallocation.OperatorCodeEQ(operatorCode),
			operatorgameallocation.TypeEQ(resourceType),
		).
		Count(ctx)
}
