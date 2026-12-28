package service

import (
	bizerrors "YoudaoNoteLm/pkg/errors"
)

// userFacingErrorMessage 将内部错误转换为纯中文可读提示（允许加简短中文阶段前缀，绝不拼原始 err）
func userFacingErrorMessage(err error, prefix, unknownFallback string) string {
	ce := bizerrors.Classify(err)
	msg := bizerrors.SanitizeUserMessage(ce.Message)
	if msg == "" {
		msg = unknownFallback
	}
	if ce.Kind == bizerrors.KindUnknown && unknownFallback != "" {
		return unknownFallback
	}
	if prefix != "" {
		return prefix + msg
	}
	return msg
}

// sanitizeErrorDetailText 清洗已生成的错误文本（如缓存中的 ErrorDetail / ErrorMsg）
func sanitizeErrorDetailText(s string) string {
	return bizerrors.SanitizeUserMessage(s)
}
