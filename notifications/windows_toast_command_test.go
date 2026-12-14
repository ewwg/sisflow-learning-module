package notifications

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestBuildWindowsToastCommandPreservesUnicodeAndUsesDesktopToastTemplate(t *testing.T) {
	const title = "Смоук-тест уведомлений"
	const body = `Проверка кириллицы: Евгения & SisFlow <OK>`

	encoded := buildWindowsToastCommand("SisFlow", title, body)
	commandBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode PowerShell command: %v", err)
	}
	if len(commandBytes)%2 != 0 {
		t.Fatalf("UTF-16LE command has odd byte length: %d", len(commandBytes))
	}
	units := make([]uint16, len(commandBytes)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(commandBytes[i*2:])
	}
	script := string(utf16.Decode(units))
	if !strings.Contains(script, "[Text.Encoding]::UTF8.GetString") {
		t.Fatal("PowerShell script does not explicitly decode UTF-8 payloads")
	}
	const marker = `$xmlText = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('`
	start := strings.Index(script, marker)
	if start < 0 {
		t.Fatal("XML payload assignment not found")
	}
	start += len(marker)
	end := strings.Index(script[start:], "'))")
	if end < 0 {
		t.Fatal("XML payload terminator not found")
	}
	xmlBytes, err := base64.StdEncoding.DecodeString(script[start : start+end])
	if err != nil {
		t.Fatalf("decode XML payload: %v", err)
	}
	xmlText := string(xmlBytes)
	for _, want := range []string{
		title,
		"Проверка кириллицы: Евгения &amp; SisFlow &lt;OK&gt;",
		`activationType="protocol" launch="" duration="short"`,
		`<audio src="ms-winsoundevent:Notification.Default" loop="false" />`,
	} {
		if !strings.Contains(xmlText, want) {
			t.Errorf("XML payload does not contain %q: %s", want, xmlText)
		}
	}
}
