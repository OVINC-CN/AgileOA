package cpctimelineSvc

import (
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/audit/auditModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/config"
	"github.com/OVINC-CN/AgileOA/src/api/internal/response"
)

func TestFindTransferTargetsBatchesNodesInTemplateOrder(t *testing.T) {
	database, mock := nodeTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta(
		"SELECT * FROM `cpc_timeline_templates` WHERE workspace_id = ? AND LOCATE(?, name) > 0 "+
			"ORDER BY id DESC LIMIT ?",
	)).WithArgs(fixtureWorkspaceID, "模板", config.Config.CPCPerson.MaxOptions+1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow(9, "空模板").AddRow(4, "目标模板"))
	mock.ExpectQuery(regexp.QuoteMeta(
		"SELECT * FROM `cpc_timeline_template_nodes` WHERE workspace_id = ? AND "+
			"timeline_template_id IN (?,?) ORDER BY timeline_template_id ASC, position ASC, node_id ASC",
	)).WithArgs(fixtureWorkspaceID, 9, 4).
		WillReturnRows(sqlmock.NewRows([]string{
			"timeline_template_id", "node_id", "field_definitions", "validation_rules",
		}).AddRow(4, "node_first", "[]", "[]"))

	audit := &auditModels.Event{Conditions: auditModels.Snapshot{}}
	targets, err := findTransferTargets(database, fixtureWorkspaceID, " 模板 ", 0, audit)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0].ID != 9 || targets[0].Definition.Nodes == nil ||
		len(targets[0].Definition.Nodes) != 0 || targets[1].ID != 4 ||
		len(targets[1].Definition.Nodes) != 1 || targets[1].Definition.Nodes[0].ID != "node_first" {
		t.Fatalf("目标目录的模板顺序或节点分组错误：%v", targets)
	}
	if !reflect.DeepEqual(audit.ReturnedIDs, []string{"9", "4"}) ||
		audit.ReturnedCount != 2 || audit.Conditions["keyword"] != "模板" {
		t.Fatalf("目标目录审计结果错误：%+v", audit)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFindTransferTargetsSkipsNodeQueryWhenEmptyOrOverLimit(t *testing.T) {
	previousLimit := config.Config.CPCPerson.MaxOptions
	config.Config.CPCPerson.MaxOptions = 1
	t.Cleanup(func() { config.Config.CPCPerson.MaxOptions = previousLimit })

	for _, test := range []struct {
		name    string
		results int
	}{{name: "empty"}, {name: "over_limit", results: 2}} {
		t.Run(test.name, func(t *testing.T) {
			database, mock := nodeTestDB(t)
			rows := sqlmock.NewRows([]string{"id", "name"})
			for i := range test.results {
				rows.AddRow(i+1, "模板")
			}
			mock.ExpectQuery(regexp.QuoteMeta(
				"SELECT * FROM `cpc_timeline_templates` WHERE workspace_id = ? ORDER BY id DESC LIMIT ?",
			)).WithArgs(fixtureWorkspaceID, 2).WillReturnRows(rows)

			audit := &auditModels.Event{Conditions: auditModels.Snapshot{}}
			targets, err := findTransferTargets(database, fixtureWorkspaceID, "", 0, audit)
			if test.results == 0 {
				if err != nil || targets == nil || len(targets) != 0 {
					t.Fatalf("无匹配模板时应返回空数组：%v，%v", targets, err)
				}
			} else {
				var businessErr *response.BusinessError
				if !errors.As(err, &businessErr) || businessErr.Status != http.StatusBadRequest ||
					businessErr.Message != "目标模板较多，请输入名称搜索" {
					t.Fatalf("超出上限时应在查询节点前返回错误：%v", err)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
