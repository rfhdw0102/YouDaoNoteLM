package storage

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"time"
)

// randomHex 生成 nBytes 字节随机数的小写十六进制字符串。
// crypto/rand 失败（极罕见）时退化为基于纳秒时间的伪随机字节，保证返回合法字符。
func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		ns := uint64(time.Now().UnixNano())
		for i := range b {
			b[i] = byte(ns >> (8 * uint(i%8)))
		}
	}
	return hex.EncodeToString(b)
}

// GenerateUploadObjectKey 生成上传对象键：uploads/<13位毫秒时间戳>-<随机hex><原扩展名>。
// 同一时刻连续调用也会因随机部分不同而得到不同的键；扩展名保留原大小写，无扩展名则不带点。
func GenerateUploadObjectKey(now time.Time, filename string) string {
	key := fmt.Sprintf("uploads/%013d-%s", now.UnixMilli(), randomHex(8))
	if ext := filepath.Ext(filename); ext != "" {
		key += ext
	}
	return key
}

// GenerateTempASRObjectKey 生成 ASR 临时音频对象键：tmp/asr/<32位随机hex>_16k.wav。
func GenerateTempASRObjectKey() string {
	return fmt.Sprintf("tmp/asr/%s_16k.wav", randomHex(16))
}
