package svc

import (
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"

	"oa.98ent.com/p9/common/audit"
	logpb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
	"oa.98ent.com/p9/log-center/sdk"
)

func newLogCenterClient(conf *zrpc.RpcClientConf) audit.Reporter {
	if conf == nil {
		return nil
	}
	zrpc.DontLogClientContentForMethod(logpb.LogCenter_ReportEvent_FullMethodName)
	client := zrpc.MustNewClient(*conf)
	reporter, err := sdk.New(logpb.NewLogCenterClient(client.Conn()), "operator-activity", nil)
	logx.Must(err)
	return reporter
}
