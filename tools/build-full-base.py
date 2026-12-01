"""Compile the supplied preset and cache pinned public lists. No private input."""
import concurrent.futures, gzip, hashlib, json, pathlib, re, urllib.request
ROOT=pathlib.Path(__file__).resolve().parents[1]
INI=ROOT/'docs/template/Custom_Clash_Full_Fallback.ini'
OUT=ROOT/'services/hub/fullbase'
META='013293aee016d9d2e9d4999cffbae91445dd38f3'
CUSTOM='b8830332b30441ef012909f70901382723dbe384'
OUT.mkdir(exist_ok=True)
rules=[]; groups=[]; jobs=[]
for line in INI.read_text().splitlines():
 if line.startswith('ruleset='):
  target,src=line[8:].split(',',1)
  if src=='[]FINAL':rules.append(dict(target=target));continue
  if src.startswith('[]'):
   geo,tag,*opts=src[2:].split(','); name=geo.lower()+'-'+tag
   url=f'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/{META}/geo/{geo.lower()}/classical/{tag}.list'
   domain=False
  else:
   form,src=src.split(':',1);file=src.split('/rule/')[1].split(',')[0].replace('.mrs','.yaml')
   url=f'https://raw.githubusercontent.com/Aethersailor/Custom_OpenClash_Rules/{CUSTOM}/rule/{file}'
   name=file.split('.')[0].lower();domain=form=='clash-domain';opts=[]
  jobs.append((url,name,domain));rules.append(dict(target=target,key=name,noResolve='no-resolve' in opts,interval=int(src.rsplit(',',1)[1]) if src.startswith('https:') else 86400))
 if line.startswith('custom_proxy_group='):
  name,kind,*elements=line.split('=',1)[1].split(chr(96)); refs=[x[2:] for x in elements if x.startswith('[]')]
  groups.append(dict(name=name,kind=kind,refs=refs))
def fetch(job):
 url,name,domain=job
 raw=urllib.request.urlopen(url,timeout=45).read().decode('utf-8-sig')
 lines=[]
 for line in raw.splitlines():
  s=line.strip()
  if not s or s.startswith('#') or s=='payload:':continue
  if url.endswith('.yaml'):
   assert s.startswith('- '),s
   s=s[2:].strip().strip("'\042")
  if domain:s=('DOMAIN-SUFFIX,'+s[2:]) if s.startswith('+.') else 'DOMAIN,'+s
  # Classical engines tokenize commas, including commas inside a regex.
  if s.startswith('DOMAIN-REGEX,'):
   def bounded(m):
    atom,lo,hi=m.group(1),int(m.group(2)),int(m.group(3))
    return '(?:'+atom*lo+(atom+'?')*(hi-lo)+')'
   s='DOMAIN-REGEX,'+re.sub(r'(\[[^\]]+\])\{(\d+),(\d+)\}',bounded,s.split(',',1)[1])
   assert s.count(',')==1,s
  if s.startswith('IP-CIDR,') and ':' in s.split(',')[1]:s='IP-CIDR6,'+s[len('IP-CIDR,'):]
  lines.append(s)
 assert lines and all(',' in s for s in lines)
 data=('payload:\n'+''.join('  - '+json.dumps(s,ensure_ascii=False)+'\n' for s in lines)).encode()
 digest=hashlib.sha256(data).hexdigest()
 (OUT/(digest+'.gz')).write_bytes(gzip.compress(data,mtime=0))
 return name,dict(sha=digest,count=len(lines),source=url)
with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:files=dict(pool.map(fetch,jobs))
(OUT/'manifest.json').write_text(json.dumps(dict(ini=hashlib.sha256(INI.read_bytes()).hexdigest(),rules=rules,groups=groups,files=files),sort_keys=True,indent=1,ensure_ascii=False)+'\n')
