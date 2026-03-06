package xiaohongshu

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
)

const creatorHomeURL = "https://creator.xiaohongshu.com/new/home"

// CreatorStats 创作者数据总览（近7天笔记统计）
type CreatorStats struct {
	Period          string `json:"period"`            // 统计周期，如 "02-27 至 03-05"
	Impressions     string `json:"impressions"`       // 曝光数
	Views           string `json:"views"`             // 观看数
	Likes           string `json:"likes"`             // 点赞数
	Comments        string `json:"comments"`          // 评论数
	NetFollowers    string `json:"net_followers"`     // 净涨粉
	NewFollowers    string `json:"new_followers"`     // 新增关注
	CoverClickRate  string `json:"cover_click_rate"`  // 封面点击率（含 %）
	VideoFinishRate string `json:"video_finish_rate"` // 视频完播率（含 %）
	Favorites       string `json:"favorites"`         // 收藏数
	Shares          string `json:"shares"`            // 分享数
	Unfollows       string `json:"unfollows"`         // 取消关注
	ProfileVisitors string `json:"profile_visitors"`  // 主页访客
}

// CreatorStatsAction 创作者数据抓取
type CreatorStatsAction struct {
	page *rod.Page
}

// NewCreatorStatsAction 创建创作者数据抓取实例
func NewCreatorStatsAction(page *rod.Page) *CreatorStatsAction {
	return &CreatorStatsAction{page: page}
}

// GetCreatorStats 获取创作者数据总览（默认近7天）
func (c *CreatorStatsAction) GetCreatorStats(ctx context.Context) (*CreatorStats, error) {
	page := c.page.Context(ctx)

	// warmup 主站，确保 cookie 激活
	logrus.Info("创作者数据：主站 warmup...")
	page.MustNavigate("https://www.xiaohongshu.com/")
	page.MustWaitDOMStable()
	time.Sleep(1 * time.Second)

	logrus.Info("导航到创作者中心首页...")
	if err := page.Navigate(creatorHomeURL); err != nil {
		return nil, fmt.Errorf("导航失败: %w", err)
	}
	page.MustWaitDOMStable()

	// 等待异步数据渲染完成
	sleepRandom(2000, 3000)

	return c.extractStats(page)
}

// extractStats 从页面 DOM 提取统计数据。
// 使用 JavaScript 搜索指标标签文本并向上溯找兄弟节点中的数值。
// 此处必须用 JS：需要在整棵 DOM 树中按文本内容匹配节点，
// 若用 go-rod 逐个遍历所有元素，每次调用都是一次 CDP round-trip，
// 对数千个 DOM 节点会极慢，JS TreeWalker 是更合适的工具。
func (c *CreatorStatsAction) extractStats(page *rod.Page) (*CreatorStats, error) {
	var rawJSON string

	err := retryDo(3, 500*time.Millisecond, func() error {
		rawJSON = page.MustEval(`() => {
			// 判断是否为纯数值或百分比（数据指标的格式）
			const isMetricValue = s => /^[\d,]+$/.test(s) || /^[\d.]+%$/.test(s);

			// 通过标签文字找到对应数值
			// 小红书创作者中心卡片结构：数值在上，标签在下，两者在同一容器内
			function findValueByLabel(labelText) {
				for (const el of document.querySelectorAll('span, div, p, em')) {
					// 只匹配直接文本恰好等于 labelText 的叶子节点
					const directText = Array.from(el.childNodes)
						.filter(n => n.nodeType === 3)
						.map(n => n.textContent.trim())
						.join('');
					if (directText !== labelText) continue;

					// 在父容器及祖父容器内搜索数值节点（深度 ≤ 2）
					let parent = el.parentElement;
					for (let d = 0; d < 2 && parent; d++, parent = parent.parentElement) {
						for (const child of parent.querySelectorAll('span, div, p, em, strong')) {
							if (child === el) continue;
							const t = child.textContent.trim();
							if (isMetricValue(t)) return t;
						}
					}
				}
				return '';
			}

			// 找统计周期文本，提取 MM-DD 至 MM-DD 部分
			function findPeriod() {
				const periodRe = /(\d{2}-\d{2}\s*至\s*\d{2}-\d{2})/;
				for (const el of document.querySelectorAll('*')) {
					const t = el.textContent.trim();
					const m = t.match(periodRe);
					if (m) return m[1].trim();
				}
				return '';
			}

			return JSON.stringify({
				period:            findPeriod(),
				impressions:       findValueByLabel('曝光数'),
				views:             findValueByLabel('观看数'),
				likes:             findValueByLabel('点赞数'),
				comments:          findValueByLabel('评论数'),
				net_followers:     findValueByLabel('净涨粉'),
				new_followers:     findValueByLabel('新增关注'),
				cover_click_rate:  findValueByLabel('封面点击率'),
				video_finish_rate: findValueByLabel('视频完播率'),
				favorites:         findValueByLabel('收藏数'),
				shares:            findValueByLabel('分享数'),
				unfollows:         findValueByLabel('取消关注'),
				profile_visitors:  findValueByLabel('主页访客'),
			});
		}`).String()

		if rawJSON == "" {
			return fmt.Errorf("页面数据尚未渲染")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var stats CreatorStats
	if err := json.Unmarshal([]byte(rawJSON), &stats); err != nil {
		return nil, fmt.Errorf("解析数据失败: %w", err)
	}

	logrus.Infof("创作者数据抓取成功: 曝光=%s 观看=%s 点赞=%s 评论=%s",
		stats.Impressions, stats.Views, stats.Likes, stats.Comments)

	return &stats, nil
}

// retryDo 简单重试辅助函数
func retryDo(attempts int, delay time.Duration, fn func() error) error {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := fn(); err != nil {
			lastErr = err
			logrus.Debugf("重试 %d/%d: %v", i+1, attempts, err)
			time.Sleep(delay)
			continue
		}
		return nil
	}
	return lastErr
}
