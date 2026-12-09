package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const title = "文件加密助手"

var buttons = [...]string{"选择密钥", "生成密钥", "加密文件", "解密文件", "取消操作"}

const cancelButton = len(buttons) - 1

type window interface {
	pick(title string) string
	save(title, name string) string
	status(text string)
	secret(title string) ([]byte, error)
	enableControls(enabled bool)
}

type workflow struct {
	window
	run      func(context.Context, []string, func(int), func(string) ([]byte, error)) error
	key      string
	dropped  []string
	done     chan result
	cancel   context.CancelFunc
	progress chan int
	prompts  chan promptRequest
}

type promptRequest struct {
	text  string
	reply chan promptResult
}

type promptResult struct {
	value []byte
	err   error
}

type result struct {
	key string
	err error
}

func Run(run func(context.Context, []string, func(int), func(string) ([]byte, error)) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return runWindow(&workflow{run: run})
}

func (app *workflow) action(index int) {
	if app.done != nil {
		if index == cancelButton && app.cancel != nil {
			app.cancel()
			app.cancel = nil
			app.progress = nil
			app.status("正在取消…")
		}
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
			app.start([]string{"keygen", "-protect", "-out", key}, key)
		}
	case 2, 3:
		if app.key == "" {
			app.status("请先选择或生成密钥。")
			return
		}
		paths := app.dropped
		if len(paths) == 0 {
			if input := app.pick("选择要处理的文件"); input != "" {
				paths = []string{input}
			}
		}
		var operations [][]string
		for _, src := range paths {
			name, command := filepath.Base(src)+".eaf", "encrypt"
			info, err := os.Stat(src)
			if err != nil {
				app.status("无法读取输入：" + err.Error())
				return
			}
			if info.IsDir() {
				if index == 3 {
					app.status("解密需要选择加密文件。")
					return
				}
				name, command = filepath.Base(src)+".tar.eaf", "encrypt-dir"
			} else if index == 3 {
				base := filepath.Base(src)
				name, command = base+".decrypted", "decrypt"
				if strings.HasSuffix(base, ".eaf") && len(base) > 4 {
					name = strings.TrimSuffix(base, ".eaf")
				}
			}
			dst := app.save("保存处理结果", name)
			if dst == "" {
				return
			}
			operations = append(operations, []string{command, "-key", app.key, "-in", src, "-out", dst})
		}
		if len(operations) != 0 {
			app.dropped = nil
			app.startQueue(operations, "")
		}
	}
}

func (app *workflow) drop(paths []string) bool {
	if app.done != nil || len(paths) == 0 || len(paths) > 32 {
		return false
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return false
		}
	}
	app.dropped = paths
	app.status("已添加 " + strconv.Itoa(len(paths)) + " 个项目，请选择加密或解密。")
	return true
}

func (app *workflow) start(args []string, key string) {
	app.startQueue([][]string{args}, key)
}

func (app *workflow) startQueue(operations [][]string, key string) {
	app.status("正在处理文件…")
	app.enableControls(false)
	done := make(chan result, 1)
	progress := make(chan int, 1)
	ctx, cancel := context.WithCancel(context.Background())
	prompts := make(chan promptRequest)
	app.prompts = prompts
	app.done, app.progress, app.cancel = done, progress, cancel
	go func() {
		defer cancel()
		var err error
		for i, args := range operations {
			err = app.run(ctx, args, func(percent int) {
				select {
				case <-progress:
				default:
				}
				progress <- (i*100 + percent) / len(operations)
			}, func(text string) ([]byte, error) {
				reply := make(chan promptResult)
				select {
				case prompts <- promptRequest{text, reply}:
					result := <-reply
					return result.value, result.err
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			})
			if err != nil {
				if len(operations) > 1 {
					err = fmt.Errorf("已完成 %d/%d 项：%w", i, len(operations), err)
				}
				break
			}
		}
		done <- result{key, err}
	}()
}

func (app *workflow) poll() {
	if app.done == nil {
		return
	}
	select {
	case request := <-app.prompts:
		text := map[string]string{
			"Key passphrase: ":        "输入密钥口令",
			"New key passphrase: ":    "设置密钥口令",
			"Repeat key passphrase: ": "再次输入密钥口令",
		}[request.text]
		secret, err := app.secret(text)
		request.reply <- promptResult{secret, err}
	case percent := <-app.progress:
		app.status(fmt.Sprintf("正在处理文件… %d%%", percent))
	case result := <-app.done:
		app.done, app.progress, app.cancel, app.prompts = nil, nil, nil, nil
		app.enableControls(true)
		switch {
		case errors.Is(result.err, context.Canceled):
			app.status("操作已取消。")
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
