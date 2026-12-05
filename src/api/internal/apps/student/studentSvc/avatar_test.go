package studentSvc

import (
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestBasicDetailLoadsSavedAvatar(t *testing.T) {
	const workspaceID = "w7m2k9p4s6n8c3x5"
	const studentID = 1
	const avatarKey = "workspaces/" + workspaceID + "/students/avatars/虚构头像.png"
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	database, err := gorm.Open(
		mysql.New(mysql.Config{Conn: connection, SkipInitializeWithVersion: true}),
		&gorm.Config{DisableAutomaticPing: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	// 详情按空间和学生编号加载已保存的原始对象键，包括早期导入的头像。
	mock.ExpectQuery("SELECT .*`s`\\.`avatar`.* FROM students AS s "+
		`WHERE s\.workspace_id = \? AND s\.id = \? LIMIT \?`).
		WithArgs(workspaceID, studentID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "avatar"}).AddRow(studentID, avatarKey))
	record, err := basicDetail(database.WithContext(t.Context()), workspaceID, studentID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Avatar != avatarKey {
		t.Fatalf("详情未读取已保存的头像对象键：%q", record.Avatar)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAvatarUploadObjectKeyLengthAndExtension(t *testing.T) {
	prefix := "apps/agile/workspaces/w7m2k9p4s6n8c3x5/students/avatars/1/012345abcd/"
	keyStem := prefix + strings.Repeat("图", 100)
	keyStem += strings.Repeat("a", 512-len(keyStem)-len(".png"))
	for _, key := range []string{
		prefix + "虚构学生 1.JPG",
		prefix + "头像.webp",
		keyStem + ".png",
	} {
		if err := validateAvatarUploadKey(key); err != nil {
			t.Fatalf("合法的头像对象键被拒绝：%v", err)
		}
	}
	for _, key := range []string{
		prefix + "头像%20.png",
		prefix + "头像?.png",
		prefix + "头像#.png",
		prefix + "头像.svg",
		keyStem + "a.png",
	} {
		if err := validateAvatarUploadKey(key); err == nil {
			t.Fatalf("越界或非法对象键被接受：%q", key)
		}
	}
}
