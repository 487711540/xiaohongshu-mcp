package browser

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"github.com/go-rod/stealth"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/headless_browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
)

// 默认探测的 CDP 端口列表
var defaultCDPPorts = []int{18800, 9222}

// Browser 统一的浏览器实例，支持自启和连接已有浏览器两种模式
type Browser struct {
	rod    *rod.Browser
	legacy *headless_browser.Browser // 自启模式使用
	owned  bool                      // true=自启浏览器，false=连接已有浏览器
}

type browserConfig struct {
	binPath string
}

type Option func(*browserConfig)

func WithBinPath(binPath string) Option {
	return func(c *browserConfig) {
		c.binPath = binPath
	}
}

// maskProxyCredentials masks username and password in proxy URL for safe logging.
func maskProxyCredentials(proxyURL string) string {
	u, err := url.Parse(proxyURL)
	if err != nil || u.User == nil {
		return proxyURL
	}
	if _, hasPassword := u.User.Password(); hasPassword {
		u.User = url.UserPassword("***", "***")
	} else {
		u.User = url.User("***")
	}
	return u.String()
}

// detectCDP 自动探测本地是否有 Chrome CDP 在运行
func detectCDP() string {
	// 优先用配置/环境变量
	if cdpURL := configs.GetCdpURL(); cdpURL != "" {
		return cdpURL
	}

	// 自动探测常用端口
	client := &http.Client{Timeout: 500 * time.Millisecond}
	for _, port := range defaultCDPPorts {
		url := fmt.Sprintf("http://localhost:%d/json/version", port)
		resp, err := client.Get(url)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == 200 {
			cdpURL := fmt.Sprintf("http://localhost:%d", port)
			logrus.Infof("自动检测到 Chrome CDP: %s", cdpURL)
			return cdpURL
		}
	}
	return ""
}

func NewBrowser(headless bool, options ...Option) *Browser {
	// 尝试连接已有浏览器（配置 > 环境变量 > 自动检测）
	if cdpURL := detectCDP(); cdpURL != "" {
		// HTTP URL → WebSocket URL
		wsURL := cdpURL
		if len(cdpURL) > 4 && cdpURL[:4] == "http" {
			u, err := launcher.ResolveURL(cdpURL)
			if err != nil {
				logrus.Warnf("CDP 连接失败，回退到自启模式: %v", err)
				goto launchNew
			}
			wsURL = u
		}

		b := rod.New().ControlURL(wsURL)
		if err := b.Connect(); err != nil {
			logrus.Warnf("CDP 连接失败，回退到自启模式: %v", err)
			goto launchNew
		}

		loadCookiesToBrowser(b)
		logrus.Infof("已连接到共享浏览器: %s", cdpURL)
		return &Browser{rod: b, owned: false}
	}

launchNew:
	// 自启模式：原有逻辑
	cfg := &browserConfig{}
	for _, opt := range options {
		opt(cfg)
	}

	opts := []headless_browser.Option{
		headless_browser.WithHeadless(headless),
		headless_browser.WithUserAgent("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.7632.117 Safari/537.36"),
	}
	if cfg.binPath != "" {
		opts = append(opts, headless_browser.WithChromeBinPath(cfg.binPath))
	}

	if proxy := os.Getenv("XHS_PROXY"); proxy != "" {
		opts = append(opts, headless_browser.WithProxy(proxy))
		logrus.Infof("Using proxy: %s", maskProxyCredentials(proxy))
	}

	cookiePath := cookies.GetCookiesFilePath()
	cookieLoader := cookies.NewLoadCookie(cookiePath)

	if data, err := cookieLoader.LoadCookies(); err == nil {
		opts = append(opts, headless_browser.WithCookies(string(data)))
		logrus.Debugf("loaded cookies from file successfully")
	} else {
		logrus.Warnf("failed to load cookies: %v", err)
	}

	legacy := headless_browser.New(opts...)
	return &Browser{legacy: legacy, owned: true}
}

// NewPage 创建带 stealth 模式的新页面
func (b *Browser) NewPage() *rod.Page {
	if b.owned {
		return b.legacy.NewPage()
	}
	return stealth.MustPage(b.rod)
}

// Close 关闭浏览器资源。连接模式下不关闭浏览器本身
func (b *Browser) Close() {
	if b.owned {
		b.legacy.Close()
	}
	// 连接模式：不关闭浏览器，page 由调用方 defer page.Close() 关闭
}

// loadCookiesToBrowser 加载 cookies 到已有浏览器
func loadCookiesToBrowser(b *rod.Browser) {
	cookiePath := cookies.GetCookiesFilePath()
	cookieLoader := cookies.NewLoadCookie(cookiePath)

	data, err := cookieLoader.LoadCookies()
	if err != nil {
		logrus.Warnf("failed to load cookies: %v", err)
		return
	}

	var cks []*proto.NetworkCookie
	if err := json.Unmarshal(data, &cks); err != nil {
		logrus.Warnf("failed to unmarshal cookies: %v", err)
		return
	}
	b.MustSetCookies(cks...)
	logrus.Debug("loaded cookies to shared browser")
}
