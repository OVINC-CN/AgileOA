package projectSvc_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/access/accessConstants"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/attachment/attachmentConstants"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/attachment/attachmentModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/project/projectModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/student/studentConstants"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/student/studentModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/user/userConstants"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/user/userModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/workspace/workspaceModels"
	"github.com/OVINC-CN/AgileOA/src/api/internal/config"
	"github.com/OVINC-CN/AgileOA/src/api/internal/db"
	"github.com/OVINC-CN/AgileOA/src/api/internal/httpd"
)

func projectVerificationDB(t *testing.T) *gorm.DB {
	t.Helper()
	if db.DB() == nil {
		t.Skip("通过 --config 指定独立项目验收数据库后运行")
	}
	dsn, err := mysql.ParseDSN(config.Config.MySQL.DSN)
	if err != nil || !strings.HasSuffix(dsn.DBName, "_project_test") {
		t.Fatal("项目验收数据库必须以 _project_test 结尾")
	}
	return db.DB().WithContext(t.Context())
}

func TestStudentProjectPreviewEligibility(t *testing.T) {
	connection := projectVerificationDB(t)
	const workspaceID = "w2m3k4p5s6n7x8r9"
	const otherWorkspaceID = "k1p2s3n4x5r6w7m8"
	create := func(record any) {
		t.Helper()
		if err := connection.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	workspaces := []workspaceModels.Workspace{
		{ID: workspaceID, Name: "虚构项目预览空间", IsEnabled: true, Revision: 1},
		{ID: otherWorkspaceID, Name: "虚构项目预览其他空间", IsEnabled: true, Revision: 1},
	}
	create(&workspaces)
	t.Cleanup(func() {
		cleanup := db.DB().WithContext(context.WithoutCancel(t.Context()))
		if err := cleanup.Delete(&workspaces).Error; err != nil {
			t.Error(err)
		}
	})
	student := studentModels.Student{
		WorkspaceID: workspaceID,
		BasicRecord: studentModels.BasicRecord{
			StudentNo: "0001",
			Name:      "虚构学生",
			Status:    studentConstants.StatusEnrolled,
			Email:     "fixture@example.com",
		},
	}
	create(&student)
	token := userConstants.StudentSessionPrefix + strings.Repeat("a1", userConstants.SessionBytes)
	digest := sha256.Sum256([]byte(token))
	future := time.Now().UTC().Add(time.Hour)
	past := future.Add(-2 * time.Hour)
	create(&userModels.StudentSession{
		WorkspaceID: workspaceID, StudentID: student.ID, StudentNo: student.StudentNo,
		Email: student.Email, TokenHash: hex.EncodeToString(digest[:]), ExpiresAt: future,
	})
	cookie := &http.Cookie{
		Name:     config.Config.User.CookieName,
		Value:    token,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	calculation := `{"enabled":true}`
	projects := []projectModels.Project{
		{WorkspaceID: workspaceID, Name: "可申报", AllowSelfApply: true, SelfApplyDeadline: &future},
		{WorkspaceID: workspaceID, Name: "已关闭", SelfApplyDeadline: &future},
		{WorkspaceID: workspaceID, Name: "已到期", AllowSelfApply: true, SelfApplyDeadline: &past},
		{WorkspaceID: workspaceID, Name: "已申报", AllowSelfApply: true, SelfApplyDeadline: &future},
		{WorkspaceID: workspaceID, Name: "已获奖", AllowSelfApply: true, SelfApplyDeadline: &future},
		{
			WorkspaceID:       otherWorkspaceID,
			Name:              "其他空间",
			AllowSelfApply:    true,
			SelfApplyDeadline: &future,
		},
	}
	for index := range projects {
		projects[index].Year = 2026
	}
	projects[0].ScoreCalculation = &calculation
	create(&projects)
	eligible := projects[0].ID
	create(&projectModels.DetailOption{WorkspaceID: workspaceID, ProjectID: eligible, Name: "虚构子项"})
	create(&projectModels.ApprovalStep{
		WorkspaceID: workspaceID, ProjectID: eligible, Position: 1, Kind: "applicant",
		SignMode: "any", AllowEdit: true, ReviewerLabel: "申报人",
	})
	create(&projectModels.Application{
		WorkspaceID: workspaceID, ProjectID: projects[3].ID, StudentID: student.ID, Status: "draft",
	})
	create(&projectModels.Participation{
		WorkspaceID: workspaceID, ProjectID: projects[4].ID, StudentID: student.ID,
	})

	// 列表和预览使用相同资格条件，绑定空间也在每次请求中复核。
	server := httpd.New()
	path := "/v1/workspaces/" + workspaceID + "/student-service/projects"
	list := decode[projectModels.StudentProjectList](
		t, request(t, server, "GET", path, nil, cookie, 200),
	)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != eligible {
		t.Fatalf("可申报项目筛选错误：%+v", list)
	}
	preview := decode[projectModels.StudentProjectPreview](
		t, request(t, server, "GET", path+"/"+strconvID(eligible), nil, cookie, 200),
	)
	if preview.ID != eligible || !preview.ScoreCalculationEnabled ||
		len(preview.DetailNames) != 1 ||
		len(preview.ApprovalSteps) != 1 ||
		preview.ApprovalSteps[0].ReviewerLabel != "申报人" {
		t.Fatalf("申报预览配置错误：%+v", preview)
	}
	for _, project := range projects[1:] {
		request(t, server, "GET", path+"/"+strconvID(project.ID), nil, cookie, 404)
	}
	otherPath := "/v1/workspaces/" + otherWorkspaceID + "/student-service/projects"
	request(t, server, "GET", otherPath+"/"+strconvID(projects[5].ID), nil, cookie, 403)

	if err := connection.Model(&projectModels.Project{}).
		Where("workspace_id = ? AND id = ?", workspaceID, eligible).
		Update("allow_self_apply", false).Error; err != nil {
		t.Fatal(err)
	}
	request(t, server, "GET", path+"/"+strconvID(eligible), nil, cookie, 404)
}

func TestManagedProjectSummaryAndDetail(t *testing.T) {
	connection := projectVerificationDB(t)
	const workspaceID = "x1r2w3m4k5p6s7n8"
	const otherWorkspaceID = "n1x2r3w4m5k6p7s8"
	workspaces := []workspaceModels.Workspace{
		{ID: workspaceID, Name: "虚构奖项列表空间", IsEnabled: true, Revision: 1},
		{ID: otherWorkspaceID, Name: "虚构奖项列表其他空间", IsEnabled: true, Revision: 1},
	}
	if err := connection.Create(&workspaces).Error; err != nil {
		t.Fatal(err)
	}
	startObjectStore(t)
	adminUser, admin := fixture(t, "fixture.awards-admin", strings.Repeat("c3", 32), true)
	user, cookie := fixture(t, "fixture.awards-viewer", strings.Repeat("d4", 32), false)
	t.Cleanup(func() {
		cleanup := db.DB().WithContext(context.WithoutCancel(t.Context()))
		if err := cleanup.Delete(&workspaces).Error; err != nil {
			t.Error(err)
		}
		if err := cleanup.Delete(&[]userModels.User{adminUser, user}).Error; err != nil {
			t.Error(err)
		}
	})

	server := httpd.New()
	actions := make([]string, 0, 3)
	actions = append(actions, accessConstants.AccessWorkspace, accessConstants.ProjectList)
	grant(t, server, admin, workspaceID, user.ID, actions)
	grant(t, server, admin, otherWorkspaceID, user.ID, actions)
	project := projectModels.Project{
		WorkspaceID: workspaceID,
		Name:        "虚构项目",
		Year:        2026,
		Revision:    1,
	}
	if err := connection.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	key := "fixture/project/虚构附件.pdf"
	digest := sha256.Sum256([]byte(key))
	file := attachmentModels.ProjectAttachment{
		ProjectID: project.ID,
		Record: attachmentModels.Record{
			WorkspaceID: workspaceID,
			ObjectKey:   key,
			ObjectHash:  hex.EncodeToString(digest[:]),
			Filename:    "虚构附件.pdf",
			ContentType: "application/pdf",
			UploadActor: "fixture",
			State:       attachmentConstants.Ready,
			Size:        8,
		},
	}
	if err := connection.Create(&file).Error; err != nil {
		t.Fatal(err)
	}

	base := "/v1/workspaces/" + workspaceID
	list := decode[struct {
		Items []map[string]json.RawMessage `json:"items"`
	}](t, request(t, server, "GET", base+"/projects", nil, cookie, 200))
	if len(list.Items) != 1 || len(list.Items[0]) != 9 || list.Items[0]["attachment_count"] != nil {
		t.Fatalf("奖项列表字段不符合摘要模型：%v", list.Items)
	}
	detail := decode[projectModels.ProjectInfo](
		t, request(t, server, "GET", base+"/projects/"+strconvID(project.ID), nil, cookie, 200),
	)
	if len(detail.AttachmentIDs) != 1 || detail.AttachmentIDs[0] != file.ID {
		t.Fatalf("奖项详情缺少附件：%v", detail.AttachmentIDs)
	}
	otherPath := "/v1/workspaces/" + otherWorkspaceID + "/projects/" + strconvID(project.ID)
	request(t, server, "GET", otherPath, nil, cookie, 404)
	request(t, server, "GET", base+"/projects/"+strconvID(project.ID), nil, admin, 403)

	download := base + "/attachments/" + strconvID(file.ID) + "/download"
	request(t, server, "GET", download, nil, cookie, 403)
	grant(
		t,
		server,
		admin,
		workspaceID,
		user.ID,
		append(actions, accessConstants.ProjectAttachmentRead),
	)
	link := decode[attachmentModels.URLData](
		t,
		request(t, server, "GET", download, nil, cookie, 200),
	)
	target, err := url.Parse(link.URL)
	if err != nil || target.Host == "" || link.Filename != file.Filename {
		t.Fatalf("附件下载未返回已授权文件：%v", err)
	}
}
