package service

import (
	"context"
	"testing"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/core/rpc/casbinx"
	"oa.98ent.com/p9/core/rpc/model"
)

func TestUpdateMenuAuthorityReplacesCasbin(t *testing.T) {
	d := testDeps(t, ModeOff)
	e, err := casbinx.New(d.Client, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Enforcer = e
	ctx := context.Background()

	page, err := d.Client.Menu.Create().SetName("User").SetTitle("user").SetMenuType(model.MenuTypeMenu).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	btn, err := d.Client.Menu.Create().SetName("UserCreate").SetTitle("create").SetMenuType(model.MenuTypeButton).SetPermission("user:create").SetParentID(page.ID).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listAPI, err := d.Client.API.Create().SetPath("/core/user/list").SetMethod("POST").SetDescription("list").SetAPIGroup("user").SetServiceName("core-api").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	createAPI, err := d.Client.API.Create().SetPath("/core/user/create").SetMethod("POST").SetDescription("create").SetAPIGroup("user").SetServiceName("core-api").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Client.API.Create().SetPath("/core/menu/list").SetMethod("POST").SetDescription("menu").SetAPIGroup("menu").SetServiceName("core-api").SetIsRequired(1).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Client.Menu.UpdateOne(page).AddAPIIDs(listAPI.ID).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Client.Menu.UpdateOne(btn).AddAPIIDs(createAPI.ID).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	role, err := d.Client.Role.Create().SetRoleCode("editor").SetRoleName("编辑").SetStatus(model.StatusNormal).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Enforcer.AddPolicy("editor", "", "/old", "GET"); err != nil {
		t.Fatal(err)
	}

	claims := &ctxdata.Claims{}
	if err := d.UpdateMenuAuthority(ctx, claims, MenuAuthReq{RoleID: role.ID, MenuIDs: []int64{page.ID}}); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetAPIAuthority(ctx, claims, role.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertAPISet(t, got, []APIAuthItem{
		{Method: "POST", Path: "/core/user/list"},
		{Method: "POST", Path: "/core/menu/list"},
	})

	ids, err := d.GetMenuAuthority(ctx, claims, role.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != page.ID {
		t.Fatalf("menu ids=%v", ids)
	}
	preview, err := d.GetMenuAPIs(ctx, []int64{page.ID, btn.ID})
	if err != nil {
		t.Fatal(err)
	}
	assertMenuAPISet(t, preview, []MenuAPIItem{
		{Method: "POST", Path: "/core/user/list", Description: "list"},
		{Method: "POST", Path: "/core/user/create", Description: "create"},
		{Method: "POST", Path: "/core/menu/list", Description: "menu"},
	})

	if err := d.UpdateMenuAuthority(ctx, claims, MenuAuthReq{RoleID: role.ID, MenuIDs: []int64{page.ID, btn.ID}}); err != nil {
		t.Fatal(err)
	}
	got, err = d.GetAPIAuthority(ctx, claims, role.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertAPISet(t, got, []APIAuthItem{
		{Method: "POST", Path: "/core/user/list"},
		{Method: "POST", Path: "/core/user/create"},
		{Method: "POST", Path: "/core/menu/list"},
	})
}

func assertAPISet(t *testing.T, got []APIAuthItem, want []APIAuthItem) {
	t.Helper()
	seen := map[string]bool{}
	for _, it := range got {
		seen[it.Method+" "+it.Path] = true
	}
	if len(seen) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for _, it := range want {
		if !seen[it.Method+" "+it.Path] {
			t.Fatalf("missing %s %s in %v", it.Method, it.Path, got)
		}
	}
}

func assertMenuAPISet(t *testing.T, got []MenuAPIItem, want []MenuAPIItem) {
	t.Helper()
	seen := map[string]string{}
	for _, it := range got {
		seen[it.Method+" "+it.Path] = it.Description
	}
	if len(seen) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for _, it := range want {
		if seen[it.Method+" "+it.Path] != it.Description {
			t.Fatalf("item %s %s got=%v", it.Method, it.Path, got)
		}
	}
}
