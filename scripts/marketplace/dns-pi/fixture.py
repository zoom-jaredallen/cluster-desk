"""Disposable TLS endpoints for the isolated qualification lab. Synthetic credentials only."""

from urllib.parse import parse_qs, urlsplit
import http.server, ssl, json, re, xml.etree.ElementTree as ET, uuid

policies = {}
records = {}
cf_records = {}
cf_zone = dict(id="a"*32, name="cloud.desk.test", status="active", paused=False,
               account=dict(id="b"*32, name="Test account"))
site = "1256a354-7123-4ffa-b653-234567890abc"


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send(self, data, kind="application/xml", status=200):
        if not isinstance(data, str):
            kind = "application/json"
            data = json.dumps(data)
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(data.encode())))
        self.end_headers()
        self.wfile.write(data.encode())

    def cloudflare(self, route, body):
        auth = self.headers.get("Authorization", "")
        if auth not in ("Bearer fixture-key-1", "Bearer fixture-key-2"):
            return self.send({}, status=403)
        query = parse_qs(urlsplit(self.path).query)
        page = int(query.get("page", ["1"])[0])
        size = int(query.get("per_page", ["50"])[0])
        base = "/client/v4/zones"
        zone = base + "/" + cf_zone["id"]
        print("Cloudflare", auth[-1], self.command, route, flush=True)
        if route == "/client/v4/accounts/" + cf_zone["account"]["id"] + "/tokens/verify" and auth.endswith("1"):
            result = dict(status="active")
        elif route == "/client/v4/user/tokens/verify" and auth.endswith("2"):
            result = dict(status="active")
        elif route == base and self.command == "GET":
            result = [cf_zone]
        elif route == zone and self.command == "GET":
            result = cf_zone
        elif route == zone + "/dns_records" and self.command == "GET":
            result = [r for r in cf_records.values() if "name" not in query or r["name"] == query["name"][0]]
        elif route.startswith(zone + "/dns_records") and self.command in ("POST","PATCH","PUT"):
            data = json.loads(body)
            batch = route.endswith("/batch")
            changes = data if batch else {"posts":[data]}
            # A target replacement is a delete/create batch even in upsert-only mode.
            for old in changes.get("deletes", []):
                prior = next((r for r in cf_records.values() if r["id"] == old["id"]), None)
                if not prior or not any(row["name"].rstrip(".") == prior["name"] and
                                        row["type"] == prior["type"] for row in changes.get("posts", [])):
                    return self.send({}, status=403)
                del cf_records[prior["name"], prior["type"]]
                print("Cloudflare replace", auth[-1], prior["type"], prior["name"], flush=True)
            for op in ("posts","puts","patches"):
                for row in changes.get(op, []):
                    name = row["name"].rstrip(".")
                    kind = row["type"]
                    if kind not in ("A","TXT") or not name.endswith("." + cf_zone["name"]) or row.get("proxied"):
                        return self.send({}, status=403)
                    row.update(id=row.get("id") or uuid.uuid4().hex, name=name, zone_id=cf_zone["id"])
                    cf_records[name,kind] = row
                    print("Cloudflare write", auth[-1], kind, name, row["content"] if kind=="A" else "", flush=True)
            result = data
        else:
            return self.send({}, status=403)
        total = len(result)
        if isinstance(result, list):
            result = result[(page-1)*size:page*size]
        self.send(dict(success=True, errors=[], messages=[], result=result,
                       result_info=dict(page=page, per_page=size, total_pages=(total+size-1)//size,
                                        count=len(result), total_count=total)))

    def run(self):
        route = self.path.split("?")[0]
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if route.startswith("/client/v4/"):
            return self.cloudflare(route, body)
        if route == "/v1/hosts" and self.headers.get("X-API-Key") == "fixture-key-1":
            return self.send(dict(data=[dict(id="abc123", type="console", reportedState=dict(hostname="Test console"))]))
        if route.startswith("/v1/connector/consoles/abc123/"):
            print("Site Manager connector", self.command, flush=True)
            route = route.removeprefix("/v1/connector/consoles/abc123")
        if route.startswith("/proxy/network"):
            key = self.headers.get("X-API-Key", "")
            if key not in ["fixture-key-1", "fixture-key-2"]:
                return self.send({}, status=403)
            print("UniFi", key[-1], self.command, route, flush=True)
            if route.endswith("/sites"):
                arr = [dict(id=site, internalReference="default", name="Test network")]
            elif site + "/dns/policies" in route:
                if self.command == "DELETE":
                    removed = policies.pop(route.split("/")[-1], None)
                    return self.send("", status=204 if removed else 404)
                if self.command in ["POST", "PUT"]:
                    d = json.loads(body)
                    if not d.get("domain", "").endswith("private.desk.test"):
                        return self.send({}, status=403)
                    uid = (
                        str(uuid.uuid4())
                        if self.command == "POST"
                        else route.split("/")[-1]
                    )
                    d["id"] = uid
                    policies[uid] = d
                    print(
                        "UniFi write",
                        key[-1],
                        d["type"],
                        d["domain"],
                        d.get("ipv4Address"),
                        flush=True,
                    )
                    return self.send(d, status=201 if self.command == "POST" else 200)
                arr = list(policies.values())
            else:
                return self.send({}, status=404)
            return self.send(
                dict(data=arr, count=len(arr), limit=100, offset=0, totalCount=len(arr))
            )
        auth = self.headers.get("Authorization", "")
        key = re.search(r"AKIA0{15}([12])/", auth)
        if not key:
            return self.send("", status=403)
        key = key[1]
        print("AWS", key, self.command, route, flush=True)

        def aws(name, content):
            self.send(
                "<"
                + name
                + 'Response xmlns="https://route53.amazonaws.com/doc/2013-04-01/">'
                + content
                + "</"
                + name
                + "Response>"
            )

        zone = "<HostedZone><Id>/hostedzone/Z1234567890</Id><Name>public.desk.test.</Name><CallerReference>test</CallerReference><Config><PrivateZone>false</PrivateZone></Config><ResourceRecordSetCount>0</ResourceRecordSetCount></HostedZone>"
        if route.endswith("/hostedzone"):
            return aws(
                "ListHostedZones",
                "<HostedZones>"
                + zone
                + "</HostedZones><Marker/><IsTruncated>false</IsTruncated><MaxItems>100</MaxItems>",
            )
        if route.endswith("/hostedzone/Z1234567890"):
            return aws("GetHostedZone", zone)
        if route.endswith("/rrset"):
            if self.command == "POST":
                root = ET.fromstring(body)
                for obj in root.iter():
                    obj.tag = obj.tag.split("}")[-1]
                for rr in root.iter("ResourceRecordSet"):
                    name = rr.findtext("Name").rstrip(".")
                    if not name.endswith("public.desk.test"):
                        return self.send("", status=403)
                    print(
                        "AWS write",
                        key,
                        rr.findtext("Type"),
                        name,
                        (
                            rr.findtext("ResourceRecords/ResourceRecord/Value")
                            if rr.findtext("Type") == "A"
                            else ""
                        ),
                        flush=True,
                    )
                    records[(name, rr.findtext("Type"))] = ET.tostring(
                        rr, encoding="unicode"
                    )
                return aws(
                    "ChangeResourceRecordSets",
                    "<ChangeInfo><Id>/change/C123</Id><Status>INSYNC</Status><SubmittedAt>2026-12-17T08:00:00Z</SubmittedAt></ChangeInfo>",
                )
            return aws(
                "ListResourceRecordSets",
                "<ResourceRecordSets>"
                + "".join(records.values())
                + "</ResourceRecordSets><IsTruncated>false</IsTruncated><MaxItems>100</MaxItems>",
            )
        return self.send("", status=404)

    do_PATCH = do_DELETE = do_GET = do_POST = do_PUT = run


server = http.server.HTTPServer(("10.42.0.1", 21443), Handler)
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain("leaf.pem", "fixture.key")
server.socket = ctx.wrap_socket(server.socket, server_side=True)
server.serve_forever()
