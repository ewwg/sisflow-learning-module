package notifications

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"net/url"
	"strings"
	"unicode/utf16"
)

// windowsToastLaunchURL resolves an in-app relative URL to an absolute HTTP URL.
// Windows protocol-activated toasts require an absolute URI to launch.
func windowsToastLaunchURL(baseURL, target string) string {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "//") {
		return ""
	}
	parsedTarget, err := url.Parse(target)
	if err != nil {
		return ""
	}
	if parsedTarget.IsAbs() {
		if parsedTarget.Scheme == "http" || parsedTarget.Scheme == "https" {
			return parsedTarget.String()
		}
		return ""
	}
	if !strings.HasPrefix(target, "/") {
		return ""
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return ""
	}
	return base.ResolveReference(parsedTarget).String()
}

// buildWindowsToastCommand creates the same ToastGeneric structure used by
// go-toast, but transports the script and payload without a legacy code page.
func buildWindowsToastCommand(appID, title, body, launchURL string) string {
	var toastXML strings.Builder
	toastXML.WriteString(`<toast activationType="protocol" launch="`)
	toastXML.WriteString(escapeToastXML(launchURL))
	toastXML.WriteString(`" duration="short"><visual><binding template="ToastGeneric">`)
	if title != "" {
		toastXML.WriteString(`<text>`)
		toastXML.WriteString(escapeToastXML(title))
		toastXML.WriteString(`</text>`)
	}
	if body != "" {
		toastXML.WriteString(`<text>`)
		toastXML.WriteString(escapeToastXML(body))
		toastXML.WriteString(`</text>`)
	}
	toastXML.WriteString(`</binding></visual><audio src="ms-winsoundevent:Notification.Default" loop="false" /></toast>`)

	appID64 := base64.StdEncoding.EncodeToString([]byte(appID))
	xml64 := base64.StdEncoding.EncodeToString([]byte(toastXML.String()))
	script := strings.Join([]string{
		"$ErrorActionPreference = 'Stop'",
		"[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null",
		"[Windows.UI.Notifications.ToastNotification, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null",
		"[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null",
		"$appId = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + appID64 + "'))",
		"$xmlText = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + xml64 + "'))",
		"$xml = New-Object Windows.Data.Xml.Dom.XmlDocument",
		"$xml.LoadXml($xmlText)",
		"$toast = New-Object Windows.UI.Notifications.ToastNotification $xml",
		"$notifier = [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId)",
		"$notifier.Show($toast)",
	}, "; ")

	units := utf16.Encode([]rune(script))
	encoded := make([]byte, len(units)*2)
	for i, unit := range units {
		encoded[i*2] = byte(unit)
		encoded[i*2+1] = byte(unit >> 8)
	}
	return base64.StdEncoding.EncodeToString(encoded)
}

func escapeToastXML(value string) string {
	var escaped bytes.Buffer
	_ = xml.EscapeText(&escaped, []byte(value))
	return escaped.String()
}
