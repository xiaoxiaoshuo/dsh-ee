package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const (
	employeeQuotaKey                  = "employee_default_monthly_token_limit"
	InitialEmployeeMonthlyLimit int64 = 1_000_000
	// 网页以 JSON number 读写，不能在保存时悄悄丢失精度。
	MaxEmployeeMonthlyLimit int64 = 1<<53 - 1
)

// 仅缺少设置时使用初始值。0 是管理员明确选择暂不分配，不能当成缺省或不限额。
func decodeEmployeeLimit(raw []byte) (int64, error) {
	if raw == nil {
		return InitialEmployeeMonthlyLimit, nil
	}
	var limit *int64
	if err := json.Unmarshal(raw, &limit); err != nil {
		return 0, err
	}
	if limit == nil || *limit < 0 || *limit > MaxEmployeeMonthlyLimit {
		return 0, errors.New("新员工默认月额度无效")
	}
	return *limit, nil
}

func employeeMonthlyLimit(ctx context.Context, db queryRower) (int64, error) {
	var raw []byte
	err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE name = ?", employeeQuotaKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return InitialEmployeeMonthlyLimit, nil
	}
	if err != nil {
		return 0, err
	}
	return decodeEmployeeLimit(raw)
}

func (s *Store) DefaultEmployeeMonthlyLimit(ctx context.Context) (int64, error) {
	return employeeMonthlyLimit(ctx, s.db)
}

// SetDefaultEmployeeMonthlyLimit 返回修改前的额度用于审计。修改不回写已存在的账号。
func (s *Store) SetDefaultEmployeeMonthlyLimit(ctx context.Context, limit, actorID int64) (int64, error) {
	if limit < 0 || limit > MaxEmployeeMonthlyLimit {
		return 0, errors.New("新员工默认月额度超出范围")
	}
	var before int64
	err := s.UpdateSettingJSON(ctx, employeeQuotaKey, actorID, func(old []byte) ([]byte, error) {
		var err error
		before, err = decodeEmployeeLimit(old)
		if err != nil {
			return nil, err
		}
		return json.Marshal(limit)
	})
	return before, err
}

// CreateUserWithDefaultQuota 只用于没有指定额度的普通建号流程。显式额度、
// 初始化管理员、应急账号和演示账号仍然通过 CreateUser 保留各自的规则。
func (s *Store) CreateUserWithDefaultQuota(ctx context.Context, u *User) error {
	return createUserWithDefaultQuota(ctx, s.db, u)
}

// Casdoor 使用开通事务读设置，额度和账号一次写入。登录、同步已有账号不走这里。
func createUserWithDefaultQuota(ctx context.Context, db interface {
	execer
	queryRower
}, u *User) error {
	var limit int64
	if u.AccountType == "" || u.AccountType == AccountHuman {
		var err error
		limit, err = employeeMonthlyLimit(ctx, db)
		if err != nil {
			return err
		}
	}
	u.MonthlyTokenLimit = &limit
	return createUser(ctx, db, u)
}
