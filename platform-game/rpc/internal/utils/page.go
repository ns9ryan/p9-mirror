package utils

func HandlePage(page, pageSize int64) (int64, int64) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 15
	}
	if pageSize > 1000 {
		pageSize = 1000
	}
	return page, pageSize
}
