import sys, numpy as np, wave
from scipy.signal import butter, lfilter, resample_poly
SR=44100
MODE=sys.argv[1] if len(sys.argv)>1 else 'app'   # app | panel
CFG={
 'app':  dict(DUR=30.0, cuts=[0.4,6.5,14.0,19.0,23.2], risers=[12.2,17.5], blips=[[8.0,8.4,8.8,9.2,9.6,10.0,10.4,10.8],[15.0,15.6,16.2,16.8]], outw=21.0, hit=26.5,
              starts={'n1':2.7,'n2':7.0,'n3':14.6,'n4':19.6,'n5':25.2}, out='../public/nodo/nodo_mix.wav'),
 'panel':dict(DUR=34.0, cuts=[0.4,6.0,12.5,19.0,25.5], risers=[10.5,17.0,23.5], blips=[[7.0,7.5,8.0,8.5],[13.5,14.0,14.5]], outw=28.5, hit=31.0,
              starts={'p1':2.6,'p2':6.8,'p3':13.2,'p4':19.8,'p5':26.4}, out='../public/nodo/panel_mix.wav'),
}[MODE]
DUR=CFG['DUR']; N=int(SR*DUR)
rng=np.random.default_rng(7)
def t(n): return np.arange(n)/SR
def lp(x,f,o=2): b,a=butter(o,f/(SR/2),'low'); return lfilter(b,a,x)
def hp(x,f,o=2): b,a=butter(o,f/(SR/2),'high'); return lfilter(b,a,x)
def add(buf,x,at):
    i=int(at*SR); e=min(N,i+len(x))
    if i<N: buf[i:e]+=x[:e-i]
BPM=120; beat=60/BPM
music=np.zeros(N)
def kick():
    n=int(.35*SR); tt=t(n); f=50+120*np.exp(-tt*30); ph=2*np.pi*np.cumsum(f)/SR
    return np.sin(ph)*np.exp(-tt*9)
def hat(op=False):
    n=int((.25 if op else .06)*SR); return hp(rng.standard_normal(n),7000)*np.exp(-t(n)*(18 if op else 70))*.35
def clap():
    n=int(.2*SR); return hp(lp(rng.standard_normal(n),6000),900)*np.exp(-t(n)*22)*.7
def saw(f,n):
    tt=t(n); return 2*((tt*f)%1)-1
def pluck(f):
    n=int(.4*SR); x=(saw(f,n)+saw(f*1.005,n))*.5; env=np.exp(-t(n)*9)
    return lp(x,2500)*env
def bass(f,d):
    n=int(d*SR); x=saw(f,n)*.6+np.sin(2*np.pi*f*t(n)); env=np.minimum(1,t(n)*80)*np.exp(-t(n)*2.5)
    return lp(x,400)*env
def pad(fs,d):
    n=int(d*SR); x=sum(saw(f,n)+saw(f*1.004,n) for f in fs); env=np.minimum(1,t(n)*1.5)*np.minimum(1,(d-t(n))*2)
    return lp(x,1400)*env*.05
roots=[55.0,43.65,65.41,49.0]
chords=[[220,261.63,329.63],[174.61,220,261.63],[261.63,329.63,392],[196,246.94,293.66]]
bars=int(DUR/(beat*4))+1
for b in range(bars):
    at=b*beat*4
    if at>=DUR: break
    ci=b%4
    add(music,pad(chords[ci],beat*4),at)
    for s in range(8):
        add(music,bass(roots[ci]*(2 if s%2 else 1),beat/2)*.8,at+s*beat/2)
    if at>=3.9:
        for s in range(16):
            semis=[0,7,12,7,3,7,12,15][s%8]+[0,-4,3,-2][ci]
            f=chords[ci][0]*2*2**(semis/12)
            add(music,pluck(f)*.22,at+s*beat/4)
    if at>=6.0:
        for k in range(4): add(music,kick()*.9,at+k*beat)
        for k in range(8): add(music,hat(),at+k*beat/2)
        for k in range(4): add(music,hat(True)*.6,at+k*beat+beat/2)
        add(music,clap(),at+beat); add(music,clap(),at+3*beat)
    elif at>=3.9:
        for k in range(4): add(music,kick()*.6,at+k*beat)
music=lp(music,14000)
sfx=np.zeros(N)
def whoosh(d=0.9,up=True):
    n=int(d*SR); x=rng.standard_normal(n); tt=t(n)/d
    fc=300+6000*(tt if up else 1-tt)
    out=np.zeros(n); blk=512
    for i in range(0,n,blk):
        f=min(max(fc[min(i,n-1)],200),16000); seg=x[i:i+blk]
        b,a=butter(2,[f*0.7/(SR/2),min(f*1.3,20000)/(SR/2)],'band'); out[i:i+blk]=lfilter(b,a,seg)
    env=np.sin(np.pi*tt)**2
    return out*env*1.2
def hit():
    n=int(1.2*SR); tt=t(n); x=np.sin(2*np.pi*45*tt)*np.exp(-tt*4)+lp(rng.standard_normal(n),3000)*np.exp(-tt*8)*.6
    return x*.9
def blip(f=1200):
    n=int(.12*SR); return np.sin(2*np.pi*f*t(n))*np.exp(-t(n)*30)*.4
def riser(d):
    n=int(d*SR); tt=t(n)/d; x=hp(rng.standard_normal(n),1500)*tt**2*.5
    f=200*(1+8*tt); ph=2*np.pi*np.cumsum(f)/SR
    return x+np.sin(ph)*tt**2*.2
cuts=CFG['cuts']
add(sfx,riser(2.0),4.4 if MODE=='app' else 4.0); add(sfx,hit(),0.5)
for c in cuts[1:]:
    add(sfx,whoosh(.7,True),c-0.5); add(sfx,hit()*.7,c)
for r in CFG['risers']: add(sfx,riser(1.6),r)
for grp in CFG['blips']:
    for k,c in enumerate(grp): add(sfx,blip(900+k*150 if len(grp)>4 else 1500),c)
add(sfx,whoosh(.5,False),CFG['outw']); add(sfx,whoosh(.4,True),CFG['outw']+.6)
add(sfx,hit(),CFG['hit'])
# voice
voice=np.zeros(N)
starts=CFG['starts']
def rd(f):
    w=wave.open(f); sr=w.getframerate(); x=np.frombuffer(w.readframes(w.getnframes()),dtype=np.int16).astype(float)/32768
    from math import gcd
    g=gcd(SR,sr); return resample_poly(x,SR//g,sr//g)  # a 44100
for k,s in starts.items():
    x=rd('vo/'+k+'.wav'); x=hp(x,90); x=x/np.max(np.abs(x))*.9
    # slight exciter + reverb tail
    ir=rng.standard_normal(int(.25*SR))*np.exp(-t(int(.25*SR))*18)*.05
    wet=np.convolve(x,ir)[:len(x)]
    add(voice,x+wet,s)
# ducking
env=np.abs(voice); env=lp(env,8,1); env=np.clip(env*4,0,1)
duck=1-.55*env
mix=music*.55*duck + sfx*.55 + voice*1.0
# fades
fi=int(.5*SR); mix[:fi]*=np.linspace(0,1,fi); fo=int(1.5*SR); mix[-fo:]*=np.linspace(1,0,fo)
mix=np.tanh(mix*1.1); mix=mix/np.max(np.abs(mix))*.92
st=np.stack([mix,np.roll(mix,60)*.98],1)
pcm=(st*32767).astype(np.int16)
w=wave.open(CFG['out'],'wb'); w.setnchannels(2); w.setsampwidth(2); w.setframerate(SR); w.writeframes(pcm.tobytes()); w.close()
print('ok',len(mix)/SR)
