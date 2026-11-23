async def test_core_sessions_are_live_and_account_private(paired_application):
    app, clients, root, authority = paired_application
    client, other = clients
    first = (await client.get("/v1/auth/me")).json()["user"]
    second = (await other.get("/v1/auth/me")).json()["user"]
    assert first["id"] != second["id"]
    assert (await client.get("/v1/auth/me", headers={"Host": "evil.test"})).status_code == 403
    assert (await client.get("/_internal/v1/authorization/live")).status_code == 404
    assert (
        await client.post("/v1/auth/logout", headers={"X-CSRF-Token": "wrong"})
    ).status_code == 403
    authority.tokens.pop("alpha-token")
    assert (await client.get("/v1/auth/me")).status_code == 401
    assert (await other.get("/v1/auth/me")).status_code == 200


async def test_old_tickets_cannot_bypass_core_and_state_is_required(application):
    app, client, root = application
    from fpl_annotation.owner_access import create_ticket

    result = await client.post("/v1/app/session", json={"ticket": create_ticket(root)})
    assert result.status_code in {401, 403}
    assert (await client.get("/app-icon.svg")).status_code == 200
    assert (
        (await client.get("/brand/missing-art.png"))
        .headers["content-type"]
        .startswith("image/svg+xml")
    )
