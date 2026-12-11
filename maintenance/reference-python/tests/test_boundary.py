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
async def test_native_audio_upload_uses_scoped_plugin_identity_without_browser_csrf(paired_application):
    import hashlib
    import hmac
    import io
    import wave
    import httpx

    app, _, _, _ = paired_application
    token = hmac.new(app.state.owner_access.state["session_secret"].encode(), b"dsh-plugin-v1", hashlib.sha256).hexdigest()
    data = io.BytesIO()
    with wave.open(data, "wb") as stream:
        stream.setnchannels(1); stream.setsampwidth(2); stream.setframerate(16000)
        stream.writeframes(b"\0\0" * 1600)
    async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://127.0.0.1:9365",
        headers={"Authorization": "Bearer " + token}) as plugin:
        response = await plugin.post("/v1/files", files={"upload": ("sample.wav", data.getvalue(), "audio/wav")})
        assert response.status_code == 200, response.text
        assert response.json()["id"]
        assert (await plugin.post("/v1/auth/logout")).status_code == 403
        assert (await plugin.post("/v1/files", headers={"Sec-Fetch-Site": "cross-site"})).status_code == 403
        assert (await plugin.post("/v1/files", headers={"Authorization": "Bearer wrong"})).status_code == 401
