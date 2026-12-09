package client

import (
	"path/filepath"
	"runtime"
	"strings"
)

const title = "文件加密助手"

var buttons = [...]string{"选择密钥", "生成密钥", "加密文件", "解密文件"}

type window interface {
	pick(title string) string
	save(title, name string) string
	status(text string)
	enableControls(enabled bool)
}

type workflow struct {
	window
	run  func([]string) error
	key  string
	done chan result
}

type result struct {
	key string
	err error
}

func Run(run func([]string) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return runWindow(&workflow{run: run})
}

func (app *workflow) action(index int) {
	if app.done != nil {
		return
	}
	switch index {
	case 0:
		if key := app.pick("选择密钥文件"); key != "" {
			app.key = key
			app.status("当前密钥：" + filepath.Base(key))
		}
	case 1:
		if key := app.save("保存新密钥", "encryption-assistant.key"); key != "" {
			app.start([]string{"keygen", "-out", key}, key)
		}
	case 2, 3:
		if app.key == "" {
			app.status("请先选择或生成密钥。")
			return
		}
		src := app.pick("选择要处理的文件")
		if src == "" {
			return
		}
		name, command := filepath.Base(src)+".eaf", "encrypt"
		if index == 3 {
			base := filepath.Base(src)
			name, command = base+".decrypted", "decrypt"
			if strings.HasSuffix(base, ".eaf") && len(base) > 4 {
				name = strings.TrimSuffix(base, ".eaf")
			}
		}
		if dst := app.save("保存处理结果", name); dst != "" {
			app.start([]string{command, "-key", app.key, "-in", src, "-out", dst}, "")
		}
	}
}

func (app *workflow) start(args []string, key string) {
	app.status("正在处理文件…")
	app.enableControls(false)
	done := make(chan result, 1)
	app.done = done
	go func() {
		done <- result{key, app.run(args)}
	}()
}

func (app *workflow) poll() {
	if app.done == nil {
		return
	}
	select {
	case result := <-app.done:
		app.done = nil
		app.enableControls(true)
		switch {
		case result.err != nil:
			app.status("操作失败：" + result.err.Error())
		case result.key != "":
			app.key = result.key
			app.status("密钥已生成并选中：" + filepath.Base(result.key))
		default:
			app.status("处理完成。当前密钥：" + filepath.Base(app.key))
		}
	default:
	}
}
