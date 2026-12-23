// Package vendorroutes lists the vendors that share URL paths, by host key. Add a vendor here when it is
// ported (CFA88 ... use the same /bet/* and /balance paths as TOP and Betby).
package vendorroutes

import (
	"oa.98ent.com/p9/game-connector/api/internal/handler/cfa88"
	"oa.98ent.com/p9/game-connector/api/internal/handler/hostroute"
	"oa.98ent.com/p9/game-connector/api/internal/handler/lucifergaming"
	"oa.98ent.com/p9/game-connector/api/internal/handler/predix"
	"oa.98ent.com/p9/game-connector/api/internal/handler/tfgaming"
	"oa.98ent.com/p9/game-connector/api/internal/handler/top"
	"oa.98ent.com/p9/game-connector/api/internal/handler/zhifeng"
	logic "oa.98ent.com/p9/game-connector/api/internal/logic/top"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/pkg/vendors/betby"
	vcf "oa.98ent.com/p9/game-connector/pkg/vendors/cfa88"
	vlg "oa.98ent.com/p9/game-connector/pkg/vendors/lucifergaming"
	vpx "oa.98ent.com/p9/game-connector/pkg/vendors/predix"
	vtf "oa.98ent.com/p9/game-connector/pkg/vendors/tfgaming"
	vtop "oa.98ent.com/p9/game-connector/pkg/vendors/top"
	vzf "oa.98ent.com/p9/game-connector/pkg/vendors/zhifeng"
)

func Table(sc *svc.ServiceContext) hostroute.Routes {
	return hostroute.Routes{
		"top.vendor": top.Actions(sc, logic.Vendor{
			Code: vtop.Code, GameKey: vtop.GameKey, Currency: vtop.Currency, Log: "top", Keys: sc.TopKeys,
		}),
		vcf.HostKey: cfa88.Actions(sc),
		vlg.HostKey: lucifergaming.Actions(sc),
		vpx.HostKey: predix.Actions(sc),
		vtf.HostKey: tfgaming.Actions(sc),
		vzf.HostKey: zhifeng.Actions(sc),
		"betby.vendor": top.Actions(sc, logic.Vendor{
			Code: betby.Code, GameKey: betby.GameKey, Currency: betby.Currency, Log: "betby", Keys: sc.BetbyKeys, Strict: true,
		}),
	}
}
