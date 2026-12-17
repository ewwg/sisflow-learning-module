package notifications

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestBuildWindowsToastCommandPreservesUnicodeAndLaunchesURL(t *testing.T) {
	const title = "Смоук-тест уведомлений"
	const body = `Проверка кириллицы: Евгения & SisFlow <OK>`
	const launchURL = "http://localhost:8081/ai?conversation_id=abc&role=trainer"

	encoded := buildWindowsToastCommand("SisFlow", title, body, launchURL)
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
		`activationType="protocol" launch="http://localhost:8081/ai?conversation_id=abc&amp;role=trainer" duration="short"`,
		`<audio src="ms-winsoundevent:Notification.Default" loop="false" />`,
	} {
		if !strings.Contains(xmlText, want) {
			t.Errorf("XML payload does not contain %q: %s", want, xmlText)
		}
	}
}

func TestWindowsToastLaunchURLResolvesLocalDeepLink(t *testing.T) {
	got := windowsToastLaunchURL("http://localhost:8081", "/ai?conversation_id=abc&role=trainer")
	want := "http://localhost:8081/ai?conversation_id=abc&role=trainer"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := windowsToastLaunchURL("http://localhost:8081", "//evil.example/path"); got != "" {
		t.Fatalf("protocol-relative target must be rejected, got %q", got)
	}
	if got := windowsToastLaunchURL("http://localhost:8081", "javascript:alert(1)"); got != "" {
		t.Fatalf("non-HTTP protocol must be rejected, got %q", got)
	}
}
