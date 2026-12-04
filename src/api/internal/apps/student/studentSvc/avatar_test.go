package studentSvc

import (
	"strings"
	"testing"
)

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
