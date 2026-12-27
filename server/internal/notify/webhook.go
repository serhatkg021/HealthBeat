package notify

// Ortak hedeflere (Slack kanalı gibi) HTTP ile gönderim. Webhook adresi bir sırdır: bilen herkes kanala yazabilir. Bu
// yüzden hiçbir hata metninde yer almaz (hatalar loga, kuyruk satırına ve panele yazılır).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	webhookTimeout = 10 * time.Second
	// maxRetryAfter, karşı tarafın isteyebileceği en uzun beklemedir.
	maxRetryAfter = time.Hour
	maxURLLength  = 2048
)

// webhookClient yönlendirme izlemez: ileti, yöneticinin girdiği adresten başka bir yere gitmez.
var webhookClient = &http.Client{
	Timeout:       webhookTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ParseWebhookURL, bir webhook adresini doğrular ve kırpılmış hâlini döndürür. Kurulumun kendi ağındaki bir hedef de
// olabileceği için http ve iç adresler kabul edilir. Dönen hata adresi içermez.
func ParseWebhookURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	switch {
	case raw == "":
		return "", errors.New("webhook adresi girilmeli")
	case len(raw) > maxURLLength:
		return "", fmt.Errorf("en çok %d karakter olabilir", maxURLLength)
	case err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "":
		return "", errors.New("https:// ile başlayan tam bir adres olmalı")
	case u.User != nil:
		return "", errors.New("kullanıcı adı ya da şifre içeremez")
	}
	return raw, nil
}

// webhookCode, yanıt gövdesinin gösterilebilir olduğu biçimdir: Slack'in "no_service" gibi kısa hata kodları. Başka bir
// gövde (ör. bir proxy'nin HTML sayfası) hata metnine alınmaz.
var webhookCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,59}$`)

// postWebhook, JSON gövdeyi adrese yollar. 2xx başarıdır; öteki yanıtlar *SendError'a çevrilir.
func postWebhook(ctx context.Context, service, target string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return &SendError{Err: fmt.Errorf("%s: the webhook address is not valid", service), Permanent: true}
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "HealthBeat")
	resp, err := webhookClient.Do(req)
	if err != nil {
		// *url.Error adresin tamamını yazar; yalnızca asıl nedeni alınır.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("%s: %w", service, err)
	}
	defer resp.Body.Close()
	reply, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	msg := fmt.Sprintf("%s: HTTP %d", service, resp.StatusCode)
	if code := strings.TrimSpace(string(reply)); webhookCode.MatchString(code) {
		msg += " (" + code + ")"
	}
	se := &SendError{Err: errors.New(msg)}
	switch code := resp.StatusCode; {
	case code == http.StatusTooManyRequests:
		se.RetryAfter = retryAfter(resp.Header.Get("Retry-After"))
	case code == http.StatusRequestTimeout || code >= 500:
	default: // yönlendirme ve öteki 4xx: aynı istek yine reddedilir
		se.Permanent = true
	}
	return se
}

// retryAfter, Retry-After başlığını (saniye) okur; yoksa ya da okunamıyorsa 0.
func retryAfter(v string) time.Duration {
	sec, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || sec <= 0 {
		return 0
	}
	if sec > int(maxRetryAfter/time.Second) {
		return maxRetryAfter
	}
	return time.Duration(sec) * time.Second
}
