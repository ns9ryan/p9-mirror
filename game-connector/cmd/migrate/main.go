// Command migrate creates or extends the tables of the gateway's PostgreSQL database (additive only; ent never
// drops a column or table here). The DSN comes from the same etcd <prefix>/postgres key the
// gateway reads; no other key is needed.
//
// With -seed it also loads the data compiled into this binary (package seed: the game catalog and vendor code
// mappings). Rows that already exist are skipped, so it can be repeated. The seed has no vendor credentials, admin
// account, player data or order history.
package main

import (
	"context"
	"flag"
	"log"

	"oa.98ent.com/p9/game-connector/pkg/config"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"
	"oa.98ent.com/p9/game-connector/seed"
)

// $env:ETCD_ENDPOINTS = "127.0.0.1:2379"; $env:ETCD_CONFIG_KEY = "/game-connector"; go run .\main.go -seed
func main() {
	doSeed := flag.Bool("seed", false, "also load the seed data (package seed)")
	flag.Parse()

	b, err := config.BootstrapFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	dbs, err := config.LoadPostgres(b, config.EtcdFactory(b)) // only <prefix>/postgres
	if err != nil {
		log.Fatal(err)
	}
	vendor := dbs[config.GameVendorDB]
	vendor.Migrate = true
	v, err := db.OpenVendor(vendor)
	if err != nil {
		log.Fatalf("%s: %v", config.GameVendorDB, err)
	}
	log.Print("migrated")

	if *doSeed {
		n, err := seed.Seed(context.Background(), v)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("seeded: %d rows inserted", n)
	}
}
