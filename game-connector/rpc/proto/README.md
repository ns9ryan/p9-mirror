The contract this gateway SERVES, now owned here: `vendors.VendorGameService` (`game.proto`, hq-bo reads the
catalog) and `user.GameUserService` (`user.proto`, game-user-service launches games and gets sports tokens).

Started as copies of `micro_service/protobuf/game-vendor-gateway/`. Differences from them: `go_package`,
`GetSportsToken` added, and the never-implemented `GetGameUserToken` stub removed. Keep existing package, service,
message and field names/numbers: they are the wire contract.

Regenerate: `go generate ./rpc`
