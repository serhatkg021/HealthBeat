package model

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Pull modunda server, panelden girilen adrese kendi ağından istek atar. Bu yüzden adres yalnızca izlenen makineyi
// gösterebilmeli: PullURL istek adresini parçalardan kurar ve sonucun gerçekten o IP'ye gittiğini denetler.

const maxPullEndpointBytes = 255

var (
	errPullEndpoint = errors.New("pull_endpoint / ile başlayan bir yol olmalı (ör. /api/v1/status)")
	errPullIP       = errors.New("ip pull modunda link-local, multicast ya da belirsiz bir adres olamaz")
)

// ValidatePullIP, pull modunda sorgulanamayacak adresleri reddeder: link-local (bulut sağlayıcılarının üst veri servisi
// 169.254.169.254 dahil), multicast ve belirsiz (0.0.0.0) adresler izlenen bir makine olamaz. Özel ağlar serbesttir.
func ValidatePullIP(ip string) error {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return errors.New("ip geçerli bir IP adresi olmalı")
	}
	addr = addr.Unmap()
	if addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return errPullIP
	}
	return nil
}

// PullURL, bir pull agent'ının sorgulanacağı adrestir.
func PullURL(ip string, port int, endpoint string) (string, error) {
	if err := ValidatePullIP(ip); err != nil {
		return "", err
	}
	if !strings.HasPrefix(endpoint, "/") || len(endpoint) > maxPullEndpointBytes {
		return "", errPullEndpoint
	}
	host := net.JoinHostPort(ip, strconv.Itoa(port)) // IPv6 adresini köşeli paranteze alır
	u, err := url.Parse("https://" + host + endpoint)
	if err != nil || u.Host != host || u.User != nil || u.Fragment != "" {
		return "", errPullEndpoint
	}
	return u.String(), nil
}
