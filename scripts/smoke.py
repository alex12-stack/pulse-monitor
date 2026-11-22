#!/usr/bin/env python3
"""Exercise a running local Pulse API. Usage: python3 scripts/smoke.py [URL].

Creates two unique development accounts and deletes its test monitor. Accounts
remain in the database; run against a development instance only.
"""
import http.cookiejar
import json
import sys
import uuid
import urllib.error
import urllib.request

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8083").rstrip("/")


class Client:
    def __init__(self):
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.csrf = None

    def call(self, method, path, body=None, expected=(200,), csrf=True):
        headers = {"Accept": "application/json"}
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        if csrf and self.csrf:
            headers["X-CSRF-Token"] = self.csrf
        request = urllib.request.Request(BASE + path, data, headers, method=method)
        try:
            response = self.opener.open(request, timeout=20)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            raw = response.read().decode()
            assert response.status in expected, (
                f"{method} {path}: expected {expected}, got {response.status}: {raw}")
            if not raw:
                return None
            if response.headers.get_content_type() == "application/json":
                return json.loads(raw)
            return raw

    def register_login(self, label):
        credentials = {"email": f"smoke-{label}-{uuid.uuid4().hex}@example.com",
                       "password": "Smoke-test-password-47!"}
        self.call("POST", "/auth/register", credentials, expected=(201,))
        session = self.call("POST", "/auth/login", credentials)
        self.csrf = session["csrf_token"]
        assert self.csrf and session["user"]["email"] == credentials["email"]
        self.call("GET", "/auth/me")


def main():
    anonymous, owner, other = Client(), Client(), Client()
    anonymous.call("GET", "/health")
    anonymous.call("GET", "/monitors", expected=(401,))
    owner.register_login("owner")
    other.register_login("other")
    payload = {"url": "https://example.com", "interval_seconds": 60}
    owner.call("POST", "/monitors", payload, expected=(403,), csrf=False)
    monitor = owner.call("POST", "/monitors", payload, expected=(201,))
    path = f'/monitors/{monitor["id"]}'
    try:
        listed = owner.call("GET", "/monitors")
        assert any(item["id"] == monitor["id"] for item in (listed or []))
        assert all(item["id"] != monitor["id"]
                   for item in (other.call("GET", "/monitors") or []))
        other.call("PATCH", path, {"interval_seconds": 120}, expected=(404,))
        other.call("POST", path + "/check", expected=(404,))
        other.call("DELETE", path, expected=(404,))
        owner.call("PATCH", path, {"interval_seconds": 120})
        owner.call("POST", path + "/check", expected=(201,))
        owner.call("GET", path + "/checks")
    finally:
        owner.call("DELETE", path, expected=(204,))
    owner.call("POST", "/auth/logout", expected=(204,))
    owner.call("GET", "/auth/me", expected=(401,))
    other.call("POST", "/auth/logout", expected=(204,))
    print("Smoke passed: health, sessions, CSRF, monitor CRUD/checks and ownership.")


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, OSError, ValueError, KeyError) as error:
        sys.exit(f"Smoke failed: {error}")
