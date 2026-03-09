package xiaohongshu

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

// ChangeCoverAction 修改已发布视频笔记的封面
type ChangeCoverAction struct {
	page *rod.Page
}

// NewChangeCoverAction 创建封面修改 action
func NewChangeCoverAction(page *rod.Page) *ChangeCoverAction {
	return &ChangeCoverAction{page: page}
}

// ChangeCover 修改指定笔记的封面图并重新发布
// 流程：笔记管理 → 找到笔记点编辑 → 修改封面 → 确认 → 发布
func (a *ChangeCoverAction) ChangeCover(ctx context.Context, noteID, coverPath string) error {
	if _, err := os.Stat(coverPath); os.IsNotExist(err) {
		return fmt.Errorf("封面图片不存在: %s", coverPath)
	}

	page := a.page.Context(ctx).Timeout(300 * time.Second)

	// 1. 导航到笔记管理页
	logrus.Info("导航到笔记管理页")
	if err := page.Navigate("https://creator.xiaohongshu.com/new/note-manager"); err != nil {
		return errors.Wrap(err, "导航到笔记管理页失败")
	}
	if err := page.WaitLoad(); err != nil {
		logrus.Warnf("等待页面加载: %v，继续尝试", err)
	}
	time.Sleep(3 * time.Second)
	if err := page.WaitDOMStable(time.Second, 0.1); err != nil {
		logrus.Warnf("等待 DOM 稳定: %v，继续尝试", err)
	}

	// 2. 在笔记管理页找到目标笔记并点击编辑
	logrus.Infof("查找笔记 %s 的编辑按钮", noteID)

	// 用 JS 遍历笔记列表，找到包含目标 ID 的笔记行，点击其"编辑"按钮
	result, err := page.Timeout(15*time.Second).Eval(`(noteID) => {
		// 笔记列表中每个笔记行的容器
		const rows = document.querySelectorAll('.note-item, .list-item, [class*="note"], tr');
		for (const row of rows) {
			const html = row.innerHTML;
			if (html.includes(noteID)) {
				// 在该行中找"编辑"按钮
				const btns = row.querySelectorAll('span, a, button, div');
				for (const btn of btns) {
					if (btn.textContent.trim() === '编辑') {
						btn.click();
						return 'clicked';
					}
				}
				return 'found_row_no_edit';
			}
		}
		// 退一步：全局搜索 DOM 中所有包含 noteID 的元素
		const all = document.querySelectorAll('*');
		let foundAny = false;
		for (const el of all) {
			for (const attr of el.attributes) {
				if (attr.value.includes(noteID)) {
					foundAny = true;
					// 从该元素向上找父容器，再找编辑按钮
					let parent = el.closest('[class*="item"], [class*="row"], [class*="note"]');
					if (parent) {
						const editBtns = parent.querySelectorAll('span, a, button, div');
						for (const btn of editBtns) {
							if (btn.textContent.trim() === '编辑') {
								btn.click();
								return 'clicked_via_attr';
							}
						}
					}
				}
			}
		}
		return foundAny ? 'found_attr_no_edit' : 'not_found';
	}`, noteID)
	if err != nil {
		return errors.Wrap(err, "查找编辑按钮失败")
	}
	status := result.Value.String()
	logrus.Infof("查找编辑按钮结果: %s", status)
	if status != "clicked" && status != "clicked_via_attr" {
		return fmt.Errorf("未能点击笔记 %s 的编辑按钮，状态: %s", noteID, status)
	}

	// 等待编辑页加载
	logrus.Info("等待编辑页加载")
	time.Sleep(5 * time.Second)
	if err := page.WaitDOMStable(2*time.Second, 0.1); err != nil {
		logrus.Warnf("等待编辑页 DOM 稳定: %v，继续尝试", err)
	}

	// 3. 修改封面
	if err := changeCoverOnPublishPage(page, coverPath); err != nil {
		return err
	}

	// 4. 点击发布（重新发布笔记）
	logrus.Info("点击发布按钮")
	publishBtn, err := page.Timeout(10*time.Second).ElementR("button", "发布")
	if err != nil {
		return errors.Wrap(err, "未找到发布按钮")
	}
	if err := publishBtn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return errors.Wrap(err, "点击发布按钮失败")
	}
	time.Sleep(3 * time.Second)

	logrus.Info("封面修改并重新发布完成")
	return nil
}

// changeCoverOnPublishPage 在发布/编辑页面上修改封面（共享函数）
// Feature A (ChangeCover) 和 Feature B (PublishVideo with cover) 都调用此函数
func changeCoverOnPublishPage(page *rod.Page, coverPath string) error {
	if _, err := os.Stat(coverPath); os.IsNotExist(err) {
		return fmt.Errorf("封面图片不存在: %s", coverPath)
	}

	// 点击封面编辑入口 .operator.default
	// 此元素在 aria 中不可见，rod Click() 会因不可交互而超时，必须用 JS 点击
	logrus.Info("等待封面编辑入口出现并用 JS 点击")
	maxWait := 30 * time.Second
	start := time.Now()
	clicked := false
	for time.Since(start) < maxWait {
		result, err := page.Eval(`() => {
			const el = document.querySelector('.operator.default');
			if (el) { el.click(); return 'clicked'; }
			return 'not found';
		}`)
		if err == nil && result.Value.String() == "clicked" {
			clicked = true
			logrus.Info("封面编辑入口已点击")
			break
		}
		time.Sleep(1 * time.Second)
	}
	if !clicked {
		return errors.New("未找到封面编辑入口(.operator.default)")
	}

	// 等待"设置封面"弹窗出现
	logrus.Info("等待设置封面弹窗")
	time.Sleep(2 * time.Second)
	dialogFound := false
	for i := 0; i < 10; i++ {
		r, e := page.Eval(`() => document.body.innerText.includes('设置封面') ? 'yes' : 'no'`)
		if e == nil && r.Value.String() == "yes" {
			dialogFound = true
			break
		}
		time.Sleep(1 * time.Second)
	}
	if !dialogFound {
		return errors.New("等待设置封面弹窗超时")
	}
	logrus.Info("设置封面弹窗已出现")
	time.Sleep(1 * time.Second)

	// 找到封面图片上传的 file input（accept 包含 image 的那个）
	logrus.Info("上传封面图片")
	fileInput, err := page.Element(`input[type="file"][accept*="image"]`)
	if err != nil {
		return errors.Wrap(err, "未找到封面图片上传输入框")
	}
	if err := fileInput.SetFiles([]string{coverPath}); err != nil {
		return errors.Wrap(err, "设置封面图片文件失败")
	}

	// 等待上传完成：轮询直到图片加载完成
	logrus.Info("等待封面图片上传完成")
	time.Sleep(3 * time.Second)

	// 点击"确定"按钮
	logrus.Info("点击确定按钮")
	confirmBtn, err := page.Timeout(10*time.Second).ElementR("button", "确定")
	if err != nil {
		return errors.Wrap(err, "未找到确定按钮")
	}
	if err := confirmBtn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return errors.Wrap(err, "点击确定按钮失败")
	}
	time.Sleep(2 * time.Second)

	logrus.Info("封面修改完成")
	return nil
}
