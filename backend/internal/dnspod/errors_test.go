package dnspod

import (
	"errors"
	"testing"

	sdkerrors "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/errors"
)

func TestGroupErrorClassification(t *testing.T) {
	sdkErr := func(code, message string) error {
		return sdkerrors.NewTencentCloudSDKError(code, message, "test")
	}
	cases := []struct {
		name    string
		err     error
		invalid bool
		exists  bool
		missing bool
	}{
		{"typed invalid name", sdkErr("InvalidParameter.GroupName", "bad name"), true, false, false},
		{"typed duplicate name", sdkErr("GroupNameExists", "taken"), false, true, false},
		{"typed missing group", sdkErr("GroupIdInvalid", "no such group"), false, false, true},
		{"text duplicate name", errors.New("分组名称已存在"), false, true, false},
		{"text missing group", errors.New("分组不存在"), false, false, true},
		// Live samples: all three share InvalidParameter.OperateFailed, so
		// the Chinese message is the only thing separating the cases.
		{"live duplicate name", sdkErr("InvalidParameter.OperateFailed", "创建记录分组操作失败，原因：分组重复。"), false, true, false},
		{"live long name", sdkErr("InvalidParameter.OperateFailed", "分组名长度超过12个字符"), true, false, false},
		{"live missing group", sdkErr("InvalidParameter.OperateFailed", "修改记录分组操作失败，原因：分组不存在或者已删除。"), false, false, true},
		// A broad marker must not swallow an unrelated upstream message.
		{"text name absent", errors.New("分组名称不存在"), false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsGroupNameInvalid(tc.err); got != tc.invalid {
				t.Errorf("IsGroupNameInvalid = %v, want %v", got, tc.invalid)
			}
			if got := IsGroupNameExists(tc.err); got != tc.exists {
				t.Errorf("IsGroupNameExists = %v, want %v", got, tc.exists)
			}
			if got := IsGroupNotFound(tc.err); got != tc.missing {
				t.Errorf("IsGroupNotFound = %v, want %v", got, tc.missing)
			}
		})
	}
}

func TestClassifiersIgnoreNil(t *testing.T) {
	if IsGroupNameInvalid(nil) || IsGroupNameExists(nil) || IsGroupNotFound(nil) {
		t.Fatal("a nil error must match nothing")
	}
}
