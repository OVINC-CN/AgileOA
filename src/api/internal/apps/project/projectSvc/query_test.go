package projectSvc

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/project/projectConstants"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/project/projectModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/pagination"
)

func TestProjectPagesReadOnlyCountAndRows(t *testing.T) {
	const workspaceID = "w7m2k9p4s6n8c3x5"
	const studentID = 60
	const projectCount = 100
	cutoff := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	for _, student := range []bool{false, true} {
		for _, size := range []int{0, 1, projectCount} {
			t.Run(fmt.Sprintf("student=%t/rows=%d", student, size), func(t *testing.T) {
				tx, mock := autoSubmitDatabase(t)
				page := pagination.Query{Page: 2, PageSize: projectCount}
				query := projectModels.Query{Query: page, Keyword: "项目"}
				scope := projectListScope(tx, workspaceID, query)
				order, columns := projectConstants.ProjectOrder, projectSummaryColumns
				filter := " FROM `projects` WHERE workspace_id = ? AND LOCATE(?, name) > 0"
				if student {
					scope = eligibleProjectScope(tx, workspaceID, studentID, query, cutoff)
					order, columns = "id DESC", projectOptionColumns
					filter += " AND allow_self_apply = ? AND (self_apply_deadline IS NULL OR " +
						"self_apply_deadline > ?) AND (NOT EXISTS (SELECT 1 FROM `project_applications` " +
						"WHERE workspace_id = ? AND project_id = projects.id AND student_id = ?) " +
						"AND NOT EXISTS (SELECT 1 FROM `project_participations` WHERE workspace_id = ? " +
						"AND project_id = projects.id AND student_id = ?))"
				}
				count := mock.ExpectQuery("^" + regexp.QuoteMeta("SELECT count(*)"+filter) + "$")
				selectPage := mock.ExpectQuery("^" + regexp.QuoteMeta(
					"SELECT "+columns+filter+" ORDER BY "+order+" LIMIT ? OFFSET ?",
				) + "$")
				if student {
					count.WithArgs(
						workspaceID,
						"项目",
						true,
						cutoff,
						workspaceID,
						studentID,
						workspaceID,
						studentID,
					)
					selectPage.WithArgs(
						workspaceID, "项目", true, cutoff, workspaceID, studentID,
						workspaceID, studentID, page.PageSize, page.PageSize,
					)
				} else {
					count.WithArgs(workspaceID, "项目")
					selectPage.WithArgs(workspaceID, "项目", page.PageSize, page.PageSize)
				}
				count.WillReturnRows(
					sqlmock.NewRows([]string{"count(*)"}).AddRow(projectCount + size),
				)
				rowColumns := []string{"id", "name", "year"}
				if !student {
					rowColumns = append(rowColumns, "description", "allow_self_apply",
						"self_apply_deadline", "revision", "created_at", "updated_at")
				}
				rows := sqlmock.NewRows(rowColumns)
				for id := 1; id <= size; id++ {
					if student {
						rows.AddRow(id, "虚构项目", 2026)
					} else {
						rows.AddRow(id, "虚构项目", 2026, "虚构说明", true, cutoff, 1, cutoff, cutoff)
					}
				}
				selectPage.WillReturnRows(rows)
				var total int64
				if student {
					items := []projectModels.ProjectOption{}
					if err := readProjectPage(
						scope,
						query,
						order,
						columns,
						&total,
						&items,
					); err != nil {
						t.Fatal(err)
					}
					if len(items) != size {
						t.Fatalf("候选项目数量不正确：%d", len(items))
					}
				} else {
					items := []projectModels.ProjectSummary{}
					if err := readProjectPage(
						scope,
						query,
						order,
						columns,
						&total,
						&items,
					); err != nil {
						t.Fatal(err)
					}
					if len(items) != size ||
						size > 0 && (items[0].ID != 1 || items[0].Name != "虚构项目") {
						t.Fatalf("项目摘要查询结果不正确：%v", items)
					}
				}
				if total != int64(projectCount+size) {
					t.Fatalf("项目总数不正确：%d", total)
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
