# Builds oui.tsv.gz (MAC prefix -> maker, for devkind.go) from the IEEE MA-L registry:
#   curl -o oui.csv https://standards-oui.ieee.org/oui/oui.csv && python3 gen.py oui.csv oui.tsv.gz
import csv,re,sys,gzip
src,dst=sys.argv[1],sys.argv[2]
suf=re.compile(r'[\s,\.]*\b(co\.?,?\s*ltd\.?|company\s+limited|co\.?\s*limited|corporation|corp\.?|incorporated|inc\.?|ltd\.?|limited|llc|l\.l\.c\.|gmbh|s\.?a\.?|s\.?p\.?a\.?|b\.?v\.?|ag|pty|plc|technologies|technology|co)\b[\s,\.]*$',re.I)
rows={}
with open(src,newline='',encoding='utf-8') as f:
    r=csv.reader(f);next(r)
    for reg,a,name,_ in r:
        if reg!='MA-L':continue
        n=' '.join(name.split())
        for _ in range(4):
            m=suf.sub('',n).strip(' ,.')
            if not m or m==n:break
            n=m
        if n.isupper() and len(n)>4: n=n.title()
        rows[a.upper()]=n[:40]
out='\n'.join(f'{k}\t{v}' for k,v in sorted(rows.items()))+'\n'
with gzip.open(dst,'wb',9) as g:g.write(out.encode())
print(len(rows),len(out))
