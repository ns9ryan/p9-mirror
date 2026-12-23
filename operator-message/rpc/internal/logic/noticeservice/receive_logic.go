package noticeservicelogic

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"oa.98ent.com/p9/operator-message/pkg/noticeevent"
	"oa.98ent.com/p9/operator-message/rpc/ent"
	"oa.98ent.com/p9/operator-message/rpc/ent/operatornotice"
	"oa.98ent.com/p9/operator-message/rpc/internal/svc"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/noticepb"

	"github.com/zeromicro/go-zero/core/logx"
)

var deliveryPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var languagePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

type ReceiveLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewReceiveLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReceiveLogic {
	return &ReceiveLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 去重保存总站官方通知；返回成功表示已落库或确认已存在，不代表已读或总站已收到回执。
func (l *ReceiveLogic) Receive(in *noticepb.ReceiveNoticeRequest) (*noticepb.ReceiveNoticeResponse, error) {
	// 先核对agent服务凭据，再按通知中的分站编码隔离保存。
	if err := l.authenticate(); err != nil {
		return nil, err
	}
	if err := validateNotice(in); err != nil {
		return nil, err
	}
	hash, err := noticeHash(in) // 规范化多语言后计算内容摘要，不包含每次重试变化的提交时间。
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "通知内容无法编码")
	}
	// 先查原结果再判断过期，成功保存后的重试即使已过期也返回原接收时间。
	result, err := l.existing(in, hash)
	if err != nil || result != nil {
		return l.completeReceive(result, err)
	}
	if in.ExpiresAt > 0 && in.ExpiresAt <= time.Now().UnixMilli() {
		return nil, status.Error(codes.InvalidArgument, "通知已过期")
	}
	// 调用单条INSERT保存通知；没有额外显式事务，数据库写入成功才返回接收成功。
	row, err := l.save(in, hash)
	if err == nil {
		return l.completeReceive(receiveResult(row, false), nil)
	}
	// 唯一索引处理并发提交；冲突后查询并比较摘要，不覆盖已有正文。
	if ent.IsConstraintError(err) {
		result, lookupErr := l.existing(in, hash)
		if lookupErr != nil || result != nil {
			return l.completeReceive(result, lookupErr)
		}
	}
	return nil, l.receiveError(err)
}

// completeReceive 仅在新保存或确认重复保存后发布提醒，保持原接收错误及回执含义。
func (l *ReceiveLogic) completeReceive(result *noticepb.ReceiveNoticeResponse, err error) (*noticepb.ReceiveNoticeResponse, error) {
	if err == nil && result != nil {
		l.publishNotice(result) // 重复投递也提醒；前端按ID去重，查询仍以PG为准。
	}
	return result, l.receiveError(err)
}

// publishNotice 最多等待一秒，失败不回滚已保存通知，不影响原WS保存回执语义。
func (l *ReceiveLogic) publishNotice(result *noticepb.ReceiveNoticeResponse) {
	// 调用Redis发布组件提醒消息API刷新；只发布分站和本地ID，不发布正文或修改已读。
	noticeevent.Publish(l.ctx, l.svcCtx.Events, l.svcCtx.Config.NoticeRedis.Channel, noticeevent.Event{
		Type:         "notice_created",    // 前端应重新查询列表和未读数。
		OperatorCode: result.OperatorCode, // 经过接收凭据核实的分站。
		NoticeID:     result.NoticeId,     // 已保存本地主键。
	})
}

// authenticate 所有分站共用agent服务密钥，缺配置或凭据不符都拒绝，不查询或写库。
func (l *ReceiveLogic) authenticate() error {
	values := metadata.ValueFromIncomingContext(l.ctx, "x-notice-service-key")
	if len(values) != 1 || values[0] == "" || len(values[0]) > 256 {
		return status.Error(codes.Unauthenticated, "缺少或无效的通知服务凭据")
	}
	expected, err := hex.DecodeString(l.svcCtx.Config.NoticeSecretHash)
	if err != nil || len(expected) != sha256.Size {
		return status.Error(codes.PermissionDenied, "通知接收服务密钥未配置或无效")
	}
	actual := sha256.Sum256([]byte(values[0])) // 将agent传入密钥做SHA-256后与配置哈希比较，不记录原文。
	if subtle.ConstantTimeCompare(expected, actual[:]) != 1 {
		return status.Error(codes.Unauthenticated, "通知服务凭据无效")
	}
	return nil
}

// validateNotice 校验来源标识及正文；RPC只有官方通知字段，不执行维护或前端传入身份。
func validateNotice(in *noticepb.ReceiveNoticeRequest) error {
	if err := validateSource(in); err != nil {
		return err
	}
	if len(in.Titles) == 0 || len(in.Titles) > 20 || len(in.Titles) != len(in.Contents) {
		return status.Error(codes.InvalidArgument, "标题和正文各须1～20种对应语言")
	}
	if err := validateTexts(in.Titles, 200); err != nil {
		return err
	}
	if err := validateTexts(in.Contents, 20000); err != nil {
		return err
	}
	for _, title := range in.Titles {
		if !slices.ContainsFunc(in.Contents, func(text *noticepb.NoticeText) bool {
			return text.LanguageCode == title.LanguageCode
		}) {
			return status.Error(codes.InvalidArgument, "标题和正文的语言须一一对应")
		}
	}
	return nil
}

// validateSource 限制来源ID、投递编号、分站编码和时间范围，不从请求取得认证凭据。
func validateSource(in *noticepb.ReceiveNoticeRequest) error {
	if in == nil || in.MessageId <= 0 || in.OperatorId <= 0 || in.SenderId <= 0 {
		return status.Error(codes.InvalidArgument, "通知来源ID无效")
	}
	if !deliveryPattern.MatchString(in.DeliveryNo) || in.Type != "official" {
		return status.Error(codes.InvalidArgument, "投递编号或通知类型无效")
	}
	if !validOperator(in.OperatorCode) {
		return status.Error(codes.InvalidArgument, "分站编码无效")
	}
	if in.SentAt <= 0 || in.SentAt > 253402300799999 || in.ExpiresAt < 0 || in.ExpiresAt > 253402300799999 {
		return status.Error(codes.InvalidArgument, "通知时间须为有效的Unix毫秒时间戳")
	}
	return nil
}

// validOperator 分站编码不允许首尾空白、无效编码或控制字符。
func validOperator(code string) bool {
	return code != "" && strings.TrimSpace(code) == code && utf8.ValidString(code) &&
		utf8.RuneCountInString(code) <= 64 && !strings.ContainsAny(code, "\x00\r\n")
}

// validateTexts 检查语言及实际字符数，不删除或改写标题正文中的空白。
func validateTexts(texts []*noticepb.NoticeText, limit int) error {
	seen := make(map[string]bool, len(texts))
	for _, text := range texts {
		if text == nil || len(text.GetLanguageCode()) > 35 || !languagePattern.MatchString(text.GetLanguageCode()) {
			return status.Error(codes.InvalidArgument, "语言编码无效")
		}
		language := strings.ToLower(text.LanguageCode)
		if seen[language] {
			return status.Error(codes.InvalidArgument, "通知语言不能重复")
		}
		if strings.TrimSpace(text.Text) == "" || !utf8.ValidString(text.Text) || strings.ContainsRune(text.Text, 0) {
			return status.Error(codes.InvalidArgument, "通知文字须为非空UTF-8内容")
		}
		if utf8.RuneCountInString(text.Text) > limit {
			return status.Error(codes.InvalidArgument, "标题最多200字，正文最多20000字")
		}
		seen[language] = true
	}
	return nil
}

// noticeHash 深拷贝并按语言排序，摘要忽略每次提交时间；其他身份、文字和有效期都必须一致。
func noticeHash(in *noticepb.ReceiveNoticeRequest) (string, error) {
	clone := proto.Clone(in).(*noticepb.ReceiveNoticeRequest)
	clone.SentAt = 0
	clone.ProtoReflect().SetUnknown(nil)
	compare := func(left, right *noticepb.NoticeText) int {
		return strings.Compare(left.LanguageCode, right.LanguageCode)
	}
	slices.SortFunc(clone.Titles, compare)
	slices.SortFunc(clone.Contents, compare)
	data, err := json.Marshal(clone)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

// existing 查询同分站同投递编号；内容一致返回原记录，不隐式更新或插入。
func (l *ReceiveLogic) existing(in *noticepb.ReceiveNoticeRequest, hash string) (*noticepb.ReceiveNoticeResponse, error) {
	row, err := l.svcCtx.DB.OperatorNotice.Query().
		Where(operatornotice.OperatorCodeEQ(in.OperatorCode), operatornotice.DeliveryNoEQ(in.DeliveryNo)).
		Only(l.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.ContentHash != hash {
		return nil, status.Error(codes.AlreadyExists, "投递编号已用于其他通知内容")
	}
	return receiveResult(row, true), nil
}

// save 单条INSERT原子保存通知，不跨库写入、不更新已读状态；数据库成功后才生成成功响应。
func (l *ReceiveLogic) save(in *noticepb.ReceiveNoticeRequest, hash string) (*ent.OperatorNotice, error) {
	titles, err := json.Marshal(in.Titles)
	if err != nil {
		return nil, err
	}
	contents, err := json.Marshal(in.Contents)
	if err != nil {
		return nil, err
	}
	var expiresAt *time.Time
	if in.ExpiresAt > 0 {
		value := time.UnixMilli(in.ExpiresAt).UTC() // 将正数有效期从Unix毫秒转成数据库UTC时间。
		expiresAt = &value
	}
	// 执行一条原子INSERT，保存正文及来源快照；唯一键防止同分站同投递编号重复入库。
	return l.svcCtx.DB.OperatorNotice.Create().
		SetOperatorCode(in.OperatorCode).                           // 凭据已核对的分站。
		SetOperatorID(in.OperatorId).                               // 总站分站ID。
		SetMessageID(in.MessageId).                                 // 原总站通知ID。
		SetDeliveryNo(in.DeliveryNo).                               // 唯一投递编号，冲突时不覆盖。
		SetContentHash(hash).                                       // 不含提交时间的内容摘要。
		SetType(operatornotice.TypeOfficial).                       // 当前只允许官方通知。
		SetTitles(titles).                                          // 保留多语言标题原文。
		SetContents(contents).                                      // 保留多语言正文原文。
		SetSenderID(in.SenderId).                                   // 原总站创建人。
		SetSentAt(time.UnixMilli(in.SentAt).UTC()).                 // 首次接收对应提交时间。
		SetNillableExpiresAt(expiresAt).                            // 0永久有效，保存NULL。
		SetReceivedAt(time.Now().UTC().Truncate(time.Millisecond)). // 首次成功接收时间。
		Save(l.ctx)
}

// receiveResult 返回原通知身份及首次保存时间，不向总站直接发送WS回执。
func receiveResult(row *ent.OperatorNotice, duplicate bool) *noticepb.ReceiveNoticeResponse {
	return &noticepb.ReceiveNoticeResponse{
		NoticeId:     row.ID,                     // 分站本地主键。
		MessageId:    row.MessageID,              // 原总站通知ID。
		DeliveryNo:   row.DeliveryNo,             // 原投递编号。
		OperatorCode: row.OperatorCode,           // 保存所属分站。
		ReceivedAt:   row.ReceivedAt.UnixMilli(), // 重复请求仍返回首次保存时间。
		IsDuplicate:  duplicate,                  // 是否返回原记录。
	}
}

// receiveError 保留冲突和取消语义；未知数据库故障仅记日志，对外返回通用错误。
func (l *ReceiveLogic) receiveError(err error) error {
	if err == nil || status.Code(err) == codes.AlreadyExists {
		return err
	}
	if l.ctx.Err() != nil {
		return status.FromContextError(l.ctx.Err()).Err()
	}
	l.Errorw("保存分站通知失败", logx.Field("error", err))
	return status.Error(codes.Internal, "保存分站通知失败，请稍后重试")
}
