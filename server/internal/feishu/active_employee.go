package feishu

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

var (
	// ErrEmployeeDenied 不能确认在职或组织归属。不能据此批量禁用账号。
	ErrEmployeeDenied = errors.New("无法确认飞书员工在职状态或部门")
	// ErrEmployeeUnavailable 仅报告服务不可用，不透传含身份标识、响应正文的原始错误。
	ErrEmployeeUnavailable = errors.New("飞书员工验证暂不可用")
)

// ActiveEmployee 只包含登录开通所需的通讯录信息，不使用手机或邮箱推断身份。
type ActiveEmployee struct {
	OpenID      string
	Name        string
	Departments []Department
}

// 使用指针区分明确返回 false 和权限不足时未返回字段。
type employmentStatus struct {
	Frozen    *bool `json:"is_frozen"`
	Resigned  *bool `json:"is_resigned"`
	Activated *bool `json:"is_activated"`
	Exited    *bool `json:"is_exited"`
	Unjoined  *bool `json:"is_unjoin"`
}

func (s employmentStatus) active() bool {
	return s.Activated != nil && *s.Activated &&
		s.Frozen != nil && !*s.Frozen && s.Resigned != nil && !*s.Resigned &&
		s.Exited != nil && !*s.Exited && s.Unjoined != nil && !*s.Unjoined
}

// LookupActiveEmployee 每次使用同一飞书应用的 tenant token 核对 open_id，
// 不扫描全员目录，也不在飞书不可用时使用旧数据。调用方应为整个查询设置超时。
func (c *Client) LookupActiveEmployee(ctx context.Context, openID string) (*ActiveEmployee, error) {
	if !strings.HasPrefix(openID, "ou_") || len(openID) <= 3 || url.PathEscape(openID) != openID {
		return nil, ErrEmployeeDenied
	}
	if c.HTTP == nil || c.ID == "" || c.Secret == "" {
		return nil, ErrEmployeeUnavailable
	}

	// 令牌请求含应用密钥，不向任何重定向目标重发请求。
	client := *c
	hc := *c.HTTP
	hc.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	client.HTTP = &hc
	token, err := client.tenantToken(ctx)
	if err != nil {
		return nil, ErrEmployeeUnavailable
	}

	var out struct {
		User struct {
			OpenID        string           `json:"open_id"`
			Name          string           `json:"name"`
			DepartmentIDs []string         `json:"department_ids"`
			Status        employmentStatus `json:"status"`
			IsAgent       bool             `json:"is_agent"`
		} `json:"user"`
	}
	path := "/open-apis/contact/v3/users/" + openID + "?user_id_type=open_id&department_id_type=open_department_id"
	if err := client.call(ctx, http.MethodGet, path, nil, &out, token); err != nil {
		return nil, employeeLookupError(err)
	}
	u := out.User
	name := strings.TrimSpace(u.Name)
	if u.OpenID != openID || name == "" || u.IsAgent || !u.Status.active() || u.DepartmentIDs == nil {
		return nil, ErrEmployeeDenied
	}

	employee := &ActiveEmployee{OpenID: openID, Name: name}
	// 根部门不授予部门权限。单独查询它需要全员可见，不适合小范围开通。
	seen := map[string]bool{"0": true}
	for _, id := range u.DepartmentIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if id == "" || id == "." || id == ".." || url.PathEscape(id) != id {
			return nil, ErrEmployeeDenied
		}
		var dept struct {
			Department struct {
				Department
				Status struct {
					Deleted *bool `json:"is_deleted"`
				} `json:"status"`
			} `json:"department"`
		}
		path := "/open-apis/contact/v3/departments/" + id + "?department_id_type=open_department_id"
		if err := client.call(ctx, http.MethodGet, path, nil, &dept, token); err != nil {
			return nil, employeeLookupError(err)
		}
		d := dept.Department
		d.Name = strings.TrimSpace(d.Name)
		if d.ID != id || d.Name == "" || d.Status.Deleted == nil || *d.Status.Deleted {
			return nil, ErrEmployeeDenied
		}
		employee.Departments = append(employee.Departments, d.Department)
	}
	return employee, nil
}

func employeeLookupError(err error) error {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case CodeNoUserAuthority, CodeUserIDInvalid, 40004, 40015: // 部门无权限或不存在
			return ErrEmployeeDenied
		}
	}
	return ErrEmployeeUnavailable
}
