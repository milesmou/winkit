//go:build windows

package uninstaller

import "testing"

func TestParseAppxList(t *testing.T) {
	const pkg = `{"Name":"Example.Calculator","PackageFullName":"Example.Calculator_1.0.0.0_x64__sample","Publisher":"CN=示例公司, C=CN","Version":"1.0.0.0","InstallLocation":"D:\\应用"}`
	for _, data := range []string{pkg, "\ufeff[" + pkg + "]\r\n"} {
		apps, err := parseAppxList([]byte(data))
		if err != nil || len(apps) != 1 {
			t.Fatalf("parse: %+v, %v", apps, err)
		}
		app := apps[0]
		if app.Name != "Calculator" || app.Publisher != "示例公司" || app.InstallLocation != `D:\应用` ||
			app.Kind != KindUWP || app.ID != "uwp:Example.Calculator_1.0.0.0_x64__sample" {
			t.Errorf("unexpected package: %+v", app)
		}
	}
	apps, err := parseAppxList([]byte("[]"))
	if err != nil || len(apps) != 0 {
		t.Fatalf("valid empty list: %+v, %v", apps, err)
	}
	for _, data := range []string{"", "null", "not JSON", "[{", `[{"Version":{}}]`} {
		if _, err := parseAppxList([]byte(data)); err == nil {
			t.Errorf("invalid response %q treated as a successful query", data)
		}
	}
}
