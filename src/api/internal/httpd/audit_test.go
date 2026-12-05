package httpd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/audit/auditConstants"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/audit/auditUtils"
)

func TestAuditSourceComesFromEntryRoute(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		method string
		path   string
		source string
	}{
		{"web-query", http.MethodGet, "/v1/system/users", auditConstants.SourceWeb},
		{"web-write", http.MethodPost, "/v1/logout", auditConstants.SourceWeb},
		{"mcp", http.MethodPost, mcpEndpointPath, auditConstants.SourceMCP},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			// 客户端伪造另一个合法来源，也不能通过请求头、查询参数或 UA 覆盖入口。
			override := auditConstants.SourceMCP
			if scenario.source == auditConstants.SourceMCP {
				override = auditConstants.SourceWeb
			}
			request := httptest.NewRequestWithContext(t.Context(), scenario.method,
				scenario.path+"?source="+override, nil)
			request.Header.Set("X-Audit-Source", override)
			request.Header.Set("User-Agent", override)
			context := echo.New().NewContext(request, httptest.NewRecorder())
			context.SetPath(scenario.path)
			handler := auditRequest(func(c echo.Context) error {
				if auditUtils.Request(c.Request().Context()).Source != scenario.source {
					t.Fatal("审计来源没有使用服务端入口")
				}
				return nil
			})
			if err := handler(context); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAuditRequestRecordsActualPathAndQuery(t *testing.T) {
	const path = "/v1/workspaces/w7m2k9p4s6n8c3x5/students/%37"
	const query = "status=%E5%9C%A8%E7%B1%8D&keyword=A%2bb%26c&status=&raw=%FF"
	const expectedQuery = "status=在籍&keyword=A%2bb%26c&status=&raw=%FF"
	request := httptest.NewRequestWithContext(
		t.Context(), http.MethodGet,
		path+"?"+query+"&%61pi_token=fixture-token&sign=fixture-signature", nil,
	)
	c := echo.New().NewContext(request, httptest.NewRecorder())
	c.SetPath("/v1/workspaces/:workspace_id/students/:id")
	handler := auditRequest(func(c echo.Context) error {
		stored := auditUtils.Request(c.Request().Context())
		if stored.Method != http.MethodGet || stored.Path != path+"?"+expectedQuery {
			t.Fatalf("审计请求信息错误：%s %s", stored.Method, stored.Path)
		}
		return nil
	})
	if err := handler(c); err != nil {
		t.Fatal(err)
	}
}
