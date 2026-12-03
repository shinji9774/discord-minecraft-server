package joinpage

import (
	"embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

//go:embed templates/*.html
var templateFiles embed.FS

var templates = template.Must(template.ParseFS(templateFiles, "templates/*.html"))

const (
	confirmTemplate    = "confirm.html"
	registeredTemplate = "registered.html"
	messageTemplate    = "message.html"
)

// 全応答に付けるヘッダ。外部リソースは読み込ませない。
var pageHeaders = map[string]string{
	"content-type":            "text/html; charset=utf-8",
	"cache-control":           "no-store",
	"referrer-policy":         "no-referrer",
	"content-security-policy": "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
}

// message はタイトルと本文だけの結果ページである。
type message struct {
	Status  int
	Title   string
	Message string
}

var (
	pageLinkInvalid = message{http.StatusNotFound, "リンクが無効です", "リンクが使えません。Discord で「/mc join」をもう一度実行してください。"}
	pageNotFound    = message{http.StatusNotFound, "ページが見つかりません", "このページは存在しません。"}
	pageNotRunning  = message{http.StatusConflict, "サーバは停止しています", "サーバが稼働中ではないため登録できませんでした。サーバを起動してから、Discord で「/mc join」をもう一度実行してください。"}
	pageLimit       = message{http.StatusConflict, "登録できません", "登録できる上限に達しました。管理者に連絡してください。"}
	pageNotIPv4     = message{http.StatusBadRequest, "登録できません", "IPv4 以外の接続元は登録できません。"}
	pageFailed      = message{http.StatusInternalServerError, "登録に失敗しました", "登録に失敗しました。Discord で「/mc join」をもう一度実行してください。"}
)

type confirmPage struct {
	SourceIP string
}

type registeredPage struct {
	SourceIP   string
	ExpiryDate string
	Endpoint   string
}

func render(status int, name string, data any) events.APIGatewayV2HTTPResponse {
	var body strings.Builder
	if err := templates.ExecuteTemplate(&body, name, data); err != nil {
		return events.APIGatewayV2HTTPResponse{StatusCode: http.StatusInternalServerError, Headers: pageHeaders}
	}
	return events.APIGatewayV2HTTPResponse{StatusCode: status, Headers: pageHeaders, Body: body.String()}
}

func renderMessage(m message) events.APIGatewayV2HTTPResponse {
	return render(m.Status, messageTemplate, m)
}
