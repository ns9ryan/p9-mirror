package utils

import (
	"encoding/json"
)

func JSON(data interface{}) string {
	bytes, _ := json.Marshal(data)
	return string(bytes)
}
