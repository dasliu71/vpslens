"""Build an indexed IP-to-ASN snapshot from the public IPtoASN TSV."""
import gzip,socket,struct,sys,zlib
rows=[]
with gzip.open(sys.argv[1],'rt') as f:
 for line in f:
  lo,hi,num,*_=line.split('\t')
  if not int(num): continue
  family=socket.AF_INET6 if ':' in lo else socket.AF_INET
  field=lambda v: socket.inet_pton(family,v).rjust(16,b'\x00')
  rows.append(field(lo)+field(hi)+struct.pack('>I',int(num)))
rows.sort()
blocks=[rows[i:i+512] for i in range(0,len(rows),512)]
with open('asn.bin','wb') as f:
 data=bytearray()
 f.write(struct.pack('>I',len(blocks)))
 for b in blocks:
  v=zlib.compress(b''.join(b),9)
  f.write(b[0][:16]+struct.pack('>II',len(data),len(v)))
  data.extend(v)
 f.write(data)
print(len(rows),len(data))
