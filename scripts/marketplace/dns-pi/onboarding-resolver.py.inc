# Loopback-only resolver for the synthetic zones in this test process.
import socket, struct, threading
sock=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
sock.bind(("127.0.0.1",21444))
def serve_dns():
    while True:
        raw,peer=sock.recvfrom(1024)
        try:
            n=12
            labels=[]
            while raw[n]:
                end=n+raw[n]+1
                labels.append(raw[n+1:end].decode("ascii"))
                n=end
            name=".".join(labels)
            if not name.endswith(".desk.test") or raw[n+1:n+5]!=b"\x00\x01\x00\x01":continue
            ip=next((p["ipv4Address"] for p in list(policies.values()) if p["domain"].rstrip(".")==name and p["type"]=="A_RECORD"),None)
            if (name,"A") in records:ip=ET.fromstring(records[name,"A"]).findtext("ResourceRecords/ResourceRecord/Value")
            if (name,"A") in cf_records:ip=cf_records[name,"A"]["content"]
            msg=raw[:2]+struct.pack(">HHHHH",0x8180 if ip else 0x8183,1,int(bool(ip)),0,0)+raw[12:n+5]
            if ip:msg+=struct.pack(">HHHIH",0xc00c,1,1,60,4)+socket.inet_aton(ip)
            sock.sendto(msg,peer)
        except (IndexError,ValueError,KeyError,UnicodeError):pass
threading.Thread(target=serve_dns,daemon=True).start()

# Model an operator deleting only the named synthetic A and ownership TXT
# in the provider console. This file is local to the private fixture directory.
from pathlib import Path

def clear_test():
    request = Path("clear-test")
    if not request.is_file():
        return
    name = request.read_text().strip()
    if not re.fullmatch(r"cd-check-[0-9a-f]{16}\.(cloud|private|public)\.desk\.test",name):
        raise ValueError("Expected a synthetic DNS test")
    names = ((name, "A"), ("k8s.a-"+name, "TXT"))
    if name.endswith(".private.desk.test"):
        ids = [uid for uid,row in policies.items()
               if (row["domain"].rstrip("."),row["type"].removesuffix("_RECORD")) in names]
        if len(ids)!=2:
            raise ValueError("Expected both UniFi records")
        for uid in ids:
            del policies[uid]
    else:
        store = cf_records if name.endswith(".cloud.desk.test") else records
        if not all(key in store for key in names):
            raise ValueError("Expected both provider records")
        for key in names:
            del store[key]
    print("Simulator cleared A and TXT",name,flush=True)
    request.unlink()

server.service_actions = clear_test
