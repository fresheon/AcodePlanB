package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type textEncoding int

const (
	utf8Plain textEncoding = iota
	utf8BOM
	utf16LE
	utf16BE
)

func decodeText(data []byte) (string, textEncoding, error) {
	encoding := utf8Plain
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		encoding, order = utf16LE, binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		encoding, order = utf16BE, binary.BigEndian
	case bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}):
		encoding = utf8BOM
		data = data[3:]
	}
	if order != nil {
		data = data[2:]
		if len(data)%2 != 0 {
			return "", encoding, fmt.Errorf("UTF-16 文件的字节数不完整")
		}
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = order.Uint16(data[2*i:])
		}
		for i := 0; i < len(units); i++ {
			unit := units[i]
			if unit >= 0xd800 && unit <= 0xdbff && i+1 < len(units) &&
				units[i+1] >= 0xdc00 && units[i+1] <= 0xdfff {
				i++
				continue
			}
			if unit >= 0xd800 && unit <= 0xdfff {
				return "", encoding, fmt.Errorf("UTF-16 文件含有无效字符")
			}
		}
		return string(utf16.Decode(units)), encoding, nil
	}
	if !utf8.Valid(data) {
		return "", encoding, fmt.Errorf("无法读取此编码。请用记事本将文件另存为 UTF-8 后重试")
	}
	return string(data), encoding, nil
}

func encodeText(content string, encoding textEncoding) []byte {
	switch encoding {
	case utf8Plain:
		return []byte(content)
	case utf8BOM:
		return []byte("\xef\xbb\xbf" + content)
	}
	var order binary.ByteOrder = binary.LittleEndian
	if encoding == utf16BE {
		order = binary.BigEndian
	}
	units := utf16.Encode([]rune(content))
	data := make([]byte, 2+len(units)*2)
	order.PutUint16(data, 0xfeff)
	for i, unit := range units {
		order.PutUint16(data[2+i*2:], unit)
	}
	return data
}

func readText(path string) (string, textEncoding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", utf8Plain, err
	}
	return decodeText(data)
}

func parseRules(content string) (map[rune]rune, error) {
	rules := make(map[rune]rune)
	for i, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		from, to, ok := strings.Cut(line, "=")
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if !ok || utf8.RuneCountInString(from) != 1 || utf8.RuneCountInString(to) != 1 {
			return nil, fmt.Errorf("规则文件第 %d 行的格式有误，应为「原字=新字」", i+1)
		}
		source, _ := utf8.DecodeRuneInString(from)
		target, _ := utf8.DecodeRuneInString(to)
		if previous, exists := rules[source]; exists && previous != target {
			return nil, fmt.Errorf("规则文件第 %d 行为「%c」重复指定了不同的替换字", i+1, source)
		}
		rules[source] = target
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("规则文件中没有可用的替换规则")
	}
	return rules, nil
}

func replaceAll(content string, rules map[rune]rune) (string, int) {
	count := 0
	result := strings.Map(func(original rune) rune {
		if target, ok := rules[original]; ok && target != original {
			count++
			return target
		}
		return original
	}, content)
	return result, count
}

func saveResult(path string, data []byte, protected ...string) error {
	destination, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, input := range protected {
		if strings.EqualFold(filepath.Clean(path), filepath.Clean(input)) {
			return fmt.Errorf("请选择其他文件名，以保留原文和规则文件")
		}
		if destination != nil {
			if info, statErr := os.Stat(input); statErr == nil && os.SameFile(info, destination) {
				return fmt.Errorf("请选择其他文件名，以保留原文和规则文件")
			}
		}
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".txt-replace-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), path)
}
