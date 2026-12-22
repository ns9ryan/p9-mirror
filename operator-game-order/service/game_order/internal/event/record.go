package event

import (
	"bytes"
	"errors"
	"strconv"
	"unicode/utf8"
)

// EncodeRecord 从同一订单事件生成 Kafka 消息的 Key 和 Value
func EncodeRecord(e OrderEvent) (key, value []byte, err error) {
	// 避免 JSON 编码替换非法字节后导致订单标识与 Key 不一致
	if !utf8.ValidString(e.OperatorCode) || !utf8.ValidString(e.OrderNo) {
		return nil, nil, errors.New("event: invalid UTF-8 in order key")
	}

	// 校验并编码订单事件
	value, err = Encode(e)
	if err != nil {
		return nil, nil, err
	}

	return recordKey(e), value, nil
}

// DecodeRecord 解码订单事件并校验 Kafka 消息 Key
func DecodeRecord(key, value []byte) (OrderEvent, error) {
	// 解码并校验订单事件
	e, err := Decode(value)
	if err != nil {
		return OrderEvent{}, err
	}

	// 缺少 Key 或 Key 与事件中的订单不一致
	if !bytes.Equal(key, recordKey(e)) {
		return OrderEvent{}, errors.New("event: missing or mismatched record key")
	}

	return e, nil
}

// recordKey 使用厅编码的字节长度标明厅编码与订单号的分界
func recordKey(e OrderEvent) []byte {
	return []byte(strconv.Itoa(len(e.OperatorCode)) + ":" + e.OperatorCode + e.OrderNo)
}
