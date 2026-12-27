package client

import (
	"fmt"
	"strings"
)

// Set once at desktop startup before any background work.
var uiLanguage = "en"

func supportedLanguage(locale string) string {
	language := strings.TrimSpace(locale)
	if i := strings.IndexAny(language, "-_.@"); i >= 0 {
		language = language[:i]
	}
	if strings.EqualFold(language, "zh") {
		return "zh"
	}
	return "en"
}

// linuxLocale follows the message locale, including GNU LANGUAGE when set.
func linuxLocale(getenv func(string) string) string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if locale := getenv(key); locale != "" {
			if locale == "C" || locale == "POSIX" {
				return locale
			}
			if preferred, _, _ := strings.Cut(getenv("LANGUAGE"), ":"); preferred != "" {
				return preferred
			}
			return locale
		}
	}
	return ""
}

func uiText(message string) string {
	if uiLanguage == "zh" {
		if translated, ok := chineseMessages[message]; ok {
			return translated
		}
	}
	return message
}

func uiFormat(message string, args ...any) string {
	return fmt.Sprintf(uiText(message), args...)
}

var chineseMessages = map[string]string{
	" %d of %d items had already finished and were saved.": "已保存 %d 项，总计 %d 项。",
	"%d items added": "已添加 %d 项",
	"%d of %d: %s":   "第 %d 项，共 %d 项：%s",
	"%s %s… %d%%":    "%s %s… %d%%",
	"%s (folder)":    "%s（文件夹）",
	"%s already exists in that folder. Existing files are never overwritten, so move or rename it, or choose another folder.": "目标文件夹中已有 %s。请移动或重命名它，或选择其他文件夹。",
	"%s and %d more": "%s 等，另有 %d 项",
	"%s file (*%s)":  "%s 文件（*%s）",
	"%s is a folder. To decrypt, add the encrypted file instead.": "%s 是文件夹。请添加要解密的文件。",
	"1   Your key":           "1   密钥",
	"2   Your files":         "2   文件",
	"3   Encrypt or decrypt": "3   加密或解密",
	"A file with that name already exists. Existing files are never overwritten, so please choose a different name.": "同名文件已存在。请选择其他名称。",
	"A lowercase letter (a-z)":                "一个小写字母（a-z）",
	"A special character, e.g. ! @ # $ % & *": "一个特殊字符，例如 ! @ # $ % & *",
	"Add":                                "添加",
	"Add a folder to encrypt":            "添加要加密的文件夹",
	"Add files":                          "添加文件",
	"Add files…":                         "添加文件…",
	"Add folder…":                        "添加文件夹…",
	"All files (*.*)":                    "所有文件（*.*）",
	"An uppercase letter (A-Z)":          "一个大写字母（A-Z）",
	"At least 8 characters":              "至少 8 个字符",
	"Both passphrases match":             "两次输入的口令一致",
	"Cancel":                             "取消",
	"Cancelled. Nothing else was saved.": "操作已取消，未再保存任何文件。",
	"Cancelling…":                        "正在取消…",
	"Checking and decrypting":            "正在校验并解密",
	"Choose a folder to save the decrypted files in": "选择保存解密文件的文件夹",
	"Choose a folder to save the encrypted files in": "选择保存加密文件的文件夹",
	"Choose a passphrase to protect your new key. You will need it every time you use the key, and it cannot be recovered if forgotten.": "请为新密钥设置口令。每次使用密钥时都需要输入口令，忘记后无法找回。",
	"Choose key…":          "选择密钥…",
	"Choose your key file": "选择密钥文件",
	"Clear list":           "清空列表",
	"Click Encrypt to create encrypted copies, or Decrypt to restore files.": "点击「加密」创建加密副本，或点击「解密」还原文件。",
	"Could not open %s: %s": "无法打开 %s：%s",
	"Create a passphrase":   "设置口令",
	"Create key":            "创建密钥",
	"Create new key…":       "创建密钥…",
	"Creating your key…":    "正在创建密钥…",
	"Decrypt":               "解密",
	"Done! %d items were decrypted and saved in %s.": "已解密 %d 项并保存到 %s。",
	"Done! %d items were encrypted and saved in %s.": "已加密 %d 项并保存到 %s。",
	"Done! %s was decrypted and saved as %s in %s.":  "已解密 %s，保存为 %s。位置：%s。",
	"Done! %s was encrypted and saved as %s in %s.":  "已加密 %s，保存为 %s。位置：%s。",
	"Encrypt":                      "加密",
	"Encrypting":                   "正在加密",
	"Encryption Assistant":         "加密助手",
	"Enter the passphrase for %s.": "请输入 %s 的口令。",
	"In %s":                        "位置：%s",
	"Next: add the files or folders you want to encrypt or decrypt.": "接下来请添加要加密或解密的文件或文件夹。",
	"Next: choose your key, or create a new one.":                    "接下来请选择或创建密钥。",
	"No files added yet":      "尚未添加文件",
	"No key selected yet":     "尚未选择密钥",
	"Package as ZIP":          "打包为 ZIP",
	"Package encrypted files": "打包加密文件",
	"Passphrase":              "口令",
	"Permission denied. Check that you are allowed to read the file and save in that folder.": "权限不足。请确认可以读取该文件并在目标文件夹中保存。",
	"Please add at least one file or folder first.":                                           "请至少添加一个文件或文件夹。",
	"Please choose or create a key first.":                                                    "请先选择或创建密钥。",
	"Please wait for the current task to finish, or click Cancel first.":                      "请等待当前任务完成，或先点击「取消」。",
	"Protect your new key":           "保护新密钥",
	"Save":                           "保存",
	"Save separately":                "分别保存",
	"Save the decrypted file as":     "另存解密文件",
	"Save the encrypted ZIP archive": "保存加密 ZIP 压缩包",
	"Save the encrypted copies of all selected items in one ZIP archive?": "将所有已选项目的加密副本保存到一个 ZIP 压缩包中吗？",
	"Save the encrypted file as":                                          "另存加密文件",
	"Save your new key":                                                   "保存新密钥",
	"Saved %d encrypted items in %s.":                                     "已将 %d 个加密项目保存到 %s。",
	"Select folder":                                                       "选择文件夹",
	"Show passphrase":                                                     "显示口令",
	"Something went wrong. ":                                              "操作失败。",
	"Start by choosing your key, or create a new one.":                    "请先选择或创建密钥。",
	"That passphrase is incorrect. Please try again. Passphrases are case-sensitive, so check that Caps Lock is off.": "口令不正确，请重试。口令区分大小写，请检查大写锁定键。",
	"The file or folder could not be found. It may have been moved or deleted.":                                       "找不到该文件或文件夹。它可能已被移动或删除。",
	"The passphrase is incorrect, or the file chosen is not a key file.":                                              "口令不正确，或所选文件不是密钥文件。",
	"This file could not be decrypted. It may have been encrypted with a different key, or it may be damaged.":        "无法解密该文件。文件可能使用了其他密钥，或已经损坏。",
	"Tip: you can also drag files and folders into this window.":                                                      "也可以把文件或文件夹拖到此窗口。",
	"Two of the items would be saved as %s. Rename one of them, or process them separately.":                          "有两个项目会保存为 %s。请重命名其中一个，或分别处理。",
	"Type it again to confirm":     "再次输入口令以确认",
	"Unlock":                       "解锁",
	"Unlock key":                   "解锁密钥",
	"Unlock your key":              "解锁密钥",
	"Use this key":                 "使用此密钥",
	"Waiting for your passphrase…": "正在等待输入口令…",
	"You can add up to %d items at a time. Process these first, then add the rest.": "一次最多可添加 %d 项。请先处理已选项目，再添加其余项目。",
	"You can drop up to %d items at a time.":                                        "一次最多可拖入 %d 项。",
	"Your new key %s is ready and selected. Keep a backup copy somewhere safe, such as a USB drive. Without the key and its passphrase, your files cannot be recovered.": "新密钥 %s 已创建并选中。请在安全的位置备份密钥。还原文件需要密钥和口令。",
	"Your passphrase needs:": "口令要求",
}
