"""Filter DB-IP country lite CSV to CN intervals. See NOTICE for attribution."""
import gzip, ipaddress, sys, base64, textwrap
data=bytearray()
with gzip.open(sys.argv[1],'rt') as db:
    for line in db:
        start,end,country=line.strip().split(',')
        if country=='CN':
            for ip in (start,end):
                data.extend(ipaddress.ip_address(ip).packed.rjust(16,b'\0'))
print('\n'.join(textwrap.wrap(base64.b64encode(gzip.compress(data,mtime=0)).decode(),100)))
