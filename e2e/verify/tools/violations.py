import re,sys,collections
t=open(sys.argv[1]).read();L=t.split('\n');c=collections.Counter();ex=collections.defaultdict(collections.OrderedDict);acts=[]
for i,l in enumerate(L):
    if re.match(r'\d\d:\d\d\.\d+ [A-Z]',l): acts.append(l[10:160])
    m=re.match(r'(\w+) was violated',l)
    if m:
        blk=[]
        for x in L[i+1:]:
            if re.match(r'\d\d:\d\d\.\d+ [A-Z]|\w+ was violated',x): break
            blk.append(x)
        b='\n'.join(blk);n=m[1];c[n]+=1
        g=re.search(r'(?:uneven|cut|light): *\n((?: +- .*\n)+)',b)
        k={'neighboursMatch':'uneven','contentFits':'cut','scrollbarsAreDark':'light'}.get(n)
        d=''
        if k:
            d=' | '.join(sorted(set(re.sub(r'\d+:\d+','T',y.strip(' -"')) for z in re.findall(k+r':\s*\n((?: +- .*\n?)+)',b) for y in z.strip('\n').split('\n'))))
        elif n=='composerInColumn': d=' '.join(sorted(set(re.findall(r'apart: ([\d.]+)',b))))
        elif n=='dialogStaysPut': d=re.sub(r'\s+',' ',' '.join(re.findall(r'(?:name|top): .*',b)))
        elif n not in('windowNeverScrolls',): d=re.sub(r'\s+',' ',b)[:int(sys.argv[2]) if len(sys.argv)>2 else 200] if n not in('clickIsAnswered','backIsOneStep') else ''
        a=' > '.join(acts[-3:]) if n in('clickIsAnswered','backIsOneStep','dialogStaysPut','windowNeverScrolls') else ''
        ex[n].setdefault((d+'  @ '+a)[:420],0);ex[n][(d+'  @ '+a)[:420]]+=1
for n,k in c.most_common():
    print(f'\n## {n}: {k}')
    for e,v in sorted(ex[n].items(),key=lambda x:-x[1])[:14]: print(f'  {v}x {e}')
