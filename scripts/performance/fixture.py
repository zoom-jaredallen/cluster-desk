"""Isolated synthetic Kubernetes API for workload tests. Serve only in a disposable namespace."""
import asyncio
import ssl
from aiohttp import web


def obj(name, namespace, **values):
    return dict(metadata=dict(name=name, namespace=namespace, uid=namespace + "-" + name, resourceVersion="1"), **values)


def resources(kind, namespace):
    for scope in ([namespace] if namespace else ["east", "west"]):
        if kind == "persistentvolumeclaims":
            for i in range(150):
                yield obj(f"volume-{i}", scope, spec={"storageClassName": "fixture", "resources": {"requests": {"storage": "1Gi"}}}, status={"phase": "Bound"})
        elif kind == "virtualmachines":
            for i in range(50):
                yield obj(f"vm-{i}", scope, spec={"template": {"spec": {"architecture": "arm64"}}}, status={"printableStatus": "Running"})
        elif kind == "virtualmachineinstances":
            for i in range(50):
                vm = obj(f"vm-{i}", scope, status={"phase": "Running", "nodeName": "edge"})
                meta = vm["metadata"]
                meta["ownerReferences"] = [dict(controller=True, kind="VirtualMachine", apiVersion="kubevirt.io/v1", uid=meta["uid"])]
                meta["uid"] += "-instance"
                yield vm
        elif kind == "nodes":
            yield obj("edge", "", status={"nodeInfo": {"architecture": "arm64"}, "allocatable": {"memory": "4Gi", "cpu": "4"}}, usage={"cpu": "200m", "memory": "256Mi"})
            return


async def handle(request):
    parts = request.path.split("/")
    namespace = parts[parts.index("namespaces") + 1] if "namespaces" in parts else ""
    if parts[-1] == "selfsubjectaccessreviews":
        return web.json_response({"status": {"allowed": True}})
    if parts[-1] == "console":
        socket = web.WebSocketResponse(protocols=("plain.kubevirt.io",))
        await socket.prepare(request)
        async for message in socket:
            if message.type == web.WSMsgType.BINARY:
                await socket.send_bytes(message.data)
        return socket
    if request.query.get("watch") == "true":
        stream = web.StreamResponse(headers={"Content-Type": "application/json"})
        await stream.prepare(request)
        for _ in range(3):
            await asyncio.sleep(10)
            await stream.write(b'{"type":"MODIFIED","object":{"metadata":{"resourceVersion":"1"}}}\n')
        return stream
    if parts[-2] in ("virtualmachines", "virtualmachineinstances"):
        for row in resources(parts[-2], namespace):
            if row["metadata"]["name"] == parts[-1]:
                return web.json_response(row)
        raise web.HTTPNotFound()
    values = list(resources(parts[-1], namespace))
    start = int(request.query.get("continue", 0))
    end = start + int(request.query.get("limit", 100))
    return web.json_response({"metadata": {"resourceVersion": "1", "continue": str(end) if end < len(values) else ""}, "items": values[start:end]})


if __name__ == "__main__":
    app = web.Application()
    app.router.add_route("*", "/{path:.*}", handle)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain("/tls/tls.crt", "/tls/tls.key")
    web.run_app(app, ssl_context=tls, port=8443, access_log=None)
