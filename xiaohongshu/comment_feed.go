package xiaohongshu

import (
	"context"
	"fmt"
	"math/rand"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/sirupsen/logrus"
)

// randomSleep 在 base 基础上加 0~jitter 的随机延迟，模拟人工操作节奏
func randomSleep(base, jitter time.Duration) {
	d := base + time.Duration(rand.Int63n(int64(jitter)))
	time.Sleep(d)
}

// CommentFeedAction 表示 Feed 评论动作
type CommentFeedAction struct {
	page *rod.Page
}

// NewCommentFeedAction 创建 Feed 评论动作
func NewCommentFeedAction(page *rod.Page) *CommentFeedAction {
	return &CommentFeedAction{page: page}
}

// PostComment 发表评论到 Feed
func (f *CommentFeedAction) PostComment(ctx context.Context, feedID, xsecToken, content string) error {
	// 不使用 Context(ctx)，避免继承外部 context 的超时
	page := f.page.Timeout(60 * time.Second)

	url := makeFeedDetailURL(feedID, xsecToken)
	logrus.Infof("打开 feed 详情页: %s", url)

	// 导航到详情页
	page.MustNavigate(url)
	page.MustWaitDOMStable()
	time.Sleep(1 * time.Second)

	// 检测页面是否可访问
	if err := checkPageAccessible(page); err != nil {
		return err
	}

	elem, err := page.Element("div.input-box div.content-edit span")
	if err != nil {
		logrus.Warnf("Failed to find comment input box: %v", err)
		return fmt.Errorf("未找到评论输入框，该帖子可能不支持评论或网页端不可访问: %w", err)
	}

	if err := elem.Click(proto.InputMouseButtonLeft, 1); err != nil {
		logrus.Warnf("Failed to click comment input box: %v", err)
		return fmt.Errorf("无法点击评论输入框: %w", err)
	}

	elem2, err := page.Element("div.input-box div.content-edit p.content-input")
	if err != nil {
		logrus.Warnf("Failed to find comment input field: %v", err)
		return fmt.Errorf("未找到评论输入区域: %w", err)
	}

	if err := elem2.Input(content); err != nil {
		logrus.Warnf("Failed to input comment content: %v", err)
		return fmt.Errorf("无法输入评论内容: %w", err)
	}

	time.Sleep(1 * time.Second)

	submitButton, err := page.Element("div.bottom button.submit")
	if err != nil {
		logrus.Warnf("Failed to find submit button: %v", err)
		return fmt.Errorf("未找到提交按钮: %w", err)
	}

	if err := submitButton.Click(proto.InputMouseButtonLeft, 1); err != nil {
		logrus.Warnf("Failed to click submit button: %v", err)
		return fmt.Errorf("无法点击提交按钮: %w", err)
	}

	time.Sleep(1 * time.Second)

	logrus.Infof("Comment posted successfully to feed: %s", feedID)
	return nil
}

// ReplyToComment 回复指定评论
// parentCommentID 非空时表示回复子评论：先定位父评论、展开子评论列表、再找目标子评论
func (f *CommentFeedAction) ReplyToComment(ctx context.Context, feedID, xsecToken, commentID, userID, content, parentCommentID string, maxAttempts int) error {
	// 增加超时时间，因为需要滚动查找评论
	// 注意：不使用 Context(ctx)，避免继承外部 context 的超时
	page := f.page.Timeout(5 * time.Minute)
	url := makeFeedDetailURL(feedID, xsecToken)
	logrus.Infof("打开 feed 详情页进行回复: %s", url)

	// 导航到详情页
	page.MustNavigate(url)
	page.MustWaitDOMStable()
	time.Sleep(1 * time.Second)

	// 检测页面是否可访问
	if err := checkPageAccessible(page); err != nil {
		return err
	}

	// 等待评论容器加载
	time.Sleep(2 * time.Second)

	var commentEl *rod.Element
	var err error

	if parentCommentID != "" {
		// 回复子评论：先找父评论，展开子评论，再找目标
		logrus.Infof("回复子评论模式: parentCommentID=%s, targetCommentID=%s", parentCommentID, commentID)
		commentEl, err = findSubComment(page, parentCommentID, commentID, userID, maxAttempts)
	} else {
		// 回复一级评论
		commentEl, err = findCommentElement(page, commentID, userID, maxAttempts)
	}

	if err != nil {
		return fmt.Errorf("无法找到评论: %w", err)
	}

	// 滚动到评论位置
	logrus.Info("滚动到评论位置...")
	commentEl.MustScrollIntoView()
	time.Sleep(1 * time.Second)

	logrus.Info("准备点击回复按钮")

	// 查找并点击回复按钮
	replyBtn, err := commentEl.Element(".right .info .interactions .reply")
	if err != nil {
		return fmt.Errorf("无法找到回复按钮: %w", err)
	}

	if err := replyBtn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return fmt.Errorf("点击回复按钮失败: %w", err)
	}

	time.Sleep(1 * time.Second)

	// 查找回复输入框
	inputEl, err := page.Element("div.input-box div.content-edit p.content-input")
	if err != nil {
		return fmt.Errorf("无法找到回复输入框: %w", err)
	}

	// 输入内容
	if err := inputEl.Input(content); err != nil {
		return fmt.Errorf("输入回复内容失败: %w", err)
	}

	time.Sleep(500 * time.Millisecond)

	// 查找并点击提交按钮
	submitBtn, err := page.Element("div.bottom button.submit")
	if err != nil {
		return fmt.Errorf("无法找到提交按钮: %w", err)
	}

	if err := submitBtn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return fmt.Errorf("点击提交按钮失败: %w", err)
	}

	time.Sleep(2 * time.Second)
	logrus.Infof("回复评论成功")
	return nil
}

// findSubComment 定位子评论：找到父评论 → 展开子评论 → 找目标子评论
func findSubComment(page *rod.Page, parentCommentID, targetCommentID, targetUserID string, maxAttempts int) (*rod.Element, error) {
	if maxAttempts <= 0 {
		maxAttempts = 20
	}

	// 1. 先找到父评论
	logrus.Infof("查找父评论: #comment-%s", parentCommentID)
	parentEl, err := findCommentElement(page, parentCommentID, "", maxAttempts)
	if err != nil {
		return nil, fmt.Errorf("找不到父评论 %s: %w", parentCommentID, err)
	}
	parentEl.MustScrollIntoView()
	time.Sleep(1 * time.Second)

	// 2. 展开子评论（反复点击"展开X条回复"直到目标出现或没有更多）
	for i := 0; i < 10; i++ {
		// 先尝试直接找目标子评论
		if targetCommentID != "" {
			selector := fmt.Sprintf("#comment-%s", targetCommentID)
			el, err := page.Timeout(2 * time.Second).Element(selector)
			if err == nil && el != nil {
				logrus.Infof("✓ 找到目标子评论: %s（展开 %d 次）", targetCommentID, i)
				return el, nil
			}
		}

		// 通过 userID 查找（子评论可能没有 #comment-{id}）
		if targetUserID != "" {
			if el := findSubCommentByUser(page, targetUserID); el != nil {
				logrus.Infof("✓ 通过 userID 找到目标子评论（展开 %d 次）", i)
				return el, nil
			}
		}

		// 点击"展开回复"按钮
		showMoreBtns, err := page.Elements(".show-more")
		if err != nil || len(showMoreBtns) == 0 {
			logrus.Info("没有更多展开按钮")
			break
		}

		clicked := false
		for _, btn := range showMoreBtns {
			visible, _ := btn.Visible()
			if !visible {
				continue
			}
			text, _ := btn.Text()
			logrus.Infof("点击展开按钮: %s", text)
			if err := btn.Click(proto.InputMouseButtonLeft, 1); err == nil {
				clicked = true
				randomSleep(1*time.Second, 500*time.Millisecond)
				break
			}
		}
		if !clicked {
			logrus.Info("没有可点击的展开按钮")
			break
		}
	}

	// 3. 最后再尝试一次
	if targetCommentID != "" {
		selector := fmt.Sprintf("#comment-%s", targetCommentID)
		el, err := page.Timeout(2 * time.Second).Element(selector)
		if err == nil && el != nil {
			logrus.Infof("✓ 最终找到目标子评论: %s", targetCommentID)
			return el, nil
		}
	}
	if targetUserID != "" {
		if el := findSubCommentByUser(page, targetUserID); el != nil {
			logrus.Info("✓ 最终通过 userID 找到目标子评论")
			return el, nil
		}
	}

	return nil, fmt.Errorf("展开子评论后仍未找到 (commentID: %s, userID: %s)", targetCommentID, targetUserID)
}

// findSubCommentByUser 在子评论区域按 userID 查找
func findSubCommentByUser(page *rod.Page, userID string) *rod.Element {
	elements, err := page.Timeout(2 * time.Second).Elements(".reply-container .comment-item, .sub-comment-list .comment-item")
	if err != nil || len(elements) == 0 {
		return nil
	}
	for _, el := range elements {
		userEl, err := el.Timeout(500 * time.Millisecond).Element(fmt.Sprintf(`[data-user-id="%s"]`, userID))
		if err == nil && userEl != nil {
			return el
		}
	}
	return nil
}

// findCommentElement 查找指定评论元素（参考 feed_detail.go 的滚动逻辑）
// maxAttempts 为调用方指定的最大尝试次数，<=0 时使用默认值 100
func findCommentElement(page *rod.Page, commentID, userID string, maxAttempts int) (*rod.Element, error) {
	if maxAttempts <= 0 {
		maxAttempts = 20
	}
	logrus.Infof("开始查找评论 - commentID: %s, userID: %s", commentID, userID)

	// 先滚动到评论区
	scrollToCommentsArea(page)
	time.Sleep(1 * time.Second)

	var lastCommentCount = 0
	stagnantChecks := 0

	logrus.Infof("开始循环查找，最大尝试次数: %d", maxAttempts)

	for attempt := 0; attempt < maxAttempts; attempt++ {
		logrus.Infof("=== 查找尝试 %d/%d ===", attempt+1, maxAttempts)

		// === 1. 检查是否到达底部 ===
		if checkEndContainer(page) {
			logrus.Info("检测到评论底部，执行最终查找...")
			if el := searchCommentInCurrentView(page, commentID, userID, attempt+1); el != nil {
				return el, nil
			}
			logrus.Info("已到达评论底部，最终查找未命中")
			break
		}

		// === 2. 获取当前评论数量 ===
		currentCount := getCommentCount(page)
		logrus.Infof("当前评论数: %d", currentCount)
		
		if currentCount != lastCommentCount {
			logrus.Infof("✓ 评论数增加: %d -> %d", lastCommentCount, currentCount)
			lastCommentCount = currentCount
			stagnantChecks = 0
		} else {
			stagnantChecks++
			if stagnantChecks%5 == 0 {
				logrus.Infof("评论数停滞 %d 次", stagnantChecks)
			}
		}

		// === 3. 停滞检测 ===
		if stagnantChecks >= 10 {
			logrus.Info("评论数量停滞超过10次，可能已加载完所有评论")
			break
		}

		// === 4. 先滚动到最后一个评论（触发懒加载）===
		if currentCount > 0 {
			logrus.Infof("滚动到最后一个评论（共 %d 条）", currentCount)
			
			// 使用 Go 获取所有评论元素
			elements, err := page.Timeout(2 * time.Second).Elements(".parent-comment, .comment-item, .comment")
			if err == nil && len(elements) > 0 {
				// 滚动到最后一个评论
				lastComment := elements[len(elements)-1]
				err := lastComment.ScrollIntoView()
				if err != nil {
					logrus.Warnf("滚动到最后一个评论失败: %v", err)
				}
			} else {
				logrus.Warnf("未找到评论元素: %v", err)
			}
			randomSleep(200*time.Millisecond, 200*time.Millisecond) // 200~400ms
		}

		// === 5. 继续向下滚动 ===
		logrus.Infof("继续向下滚动...")
		_, err := page.Eval(`() => { window.scrollBy(0, window.innerHeight * 0.8); return true; }`)
		if err != nil {
			logrus.Warnf("滚动失败: %v", err)
		}
		randomSleep(300*time.Millisecond, 400*time.Millisecond) // 300~700ms

		// === 6. 滚动后立即查找（边滚动边查找）===
		if el := searchCommentInCurrentView(page, commentID, userID, attempt+1); el != nil {
			return el, nil
		}

		logrus.Infof("本次尝试未找到目标评论，继续下一轮...")

		// === 7. 等待内容加载 ===
		randomSleep(500*time.Millisecond, 600*time.Millisecond) // 500~1100ms
	}

	return nil, fmt.Errorf("未找到评论 (commentID: %s, userID: %s), 尝试次数: %d", commentID, userID, maxAttempts)
}

func searchCommentInCurrentView(page *rod.Page, commentID, userID string, attempt int) *rod.Element {
	// 优先通过 commentID 查找（使用 Timeout 避免长时间等待）
	if commentID != "" {
		selector := fmt.Sprintf("#comment-%s", commentID)
		logrus.Infof("尝试通过 commentID 查找: %s", selector)

		el, err := page.Timeout(2 * time.Second).Element(selector)
		if err == nil && el != nil {
			logrus.Infof("✓ 通过 commentID 找到评论: %s (尝试 %d 次)", commentID, attempt)
			return el
		}
		logrus.Infof("未找到 commentID (2秒超时)")
	}

	// 通过 userID 查找
	if userID != "" {
		logrus.Infof("尝试通过 userID 查找: %s", userID)

		elements, err := page.Timeout(2 * time.Second).Elements(".comment-item, .comment, .parent-comment")
		if err == nil && len(elements) > 0 {
			logrus.Infof("找到 %d 个评论元素", len(elements))
			for i, el := range elements {
				// 快速检查，不等待
				userEl, err := el.Timeout(500 * time.Millisecond).Element(fmt.Sprintf(`[data-user-id="%s"]`, userID))
				if err == nil && userEl != nil {
					logrus.Infof("✓ 通过 userID 在第 %d 个元素中找到评论: %s (尝试 %d 次)", i+1, userID, attempt)
					return el
				}
			}
			logrus.Infof("在 %d 个元素中未找到匹配的 userID", len(elements))
		} else {
			logrus.Infof("获取评论元素失败或超时: %v", err)
		}
	}

	return nil
}
