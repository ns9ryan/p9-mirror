package nums

type CaptchaMode int

const (
	CaptchaNone  CaptchaMode = 0 // 不验证
	CaptchaDrag  CaptchaMode = 1 // 拖拽验证
	CaptchaImage CaptchaMode = 2 // 图形验证
)
