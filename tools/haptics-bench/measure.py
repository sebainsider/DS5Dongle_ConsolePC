"""Compare the original and rounded haptics packets emitted under ideal transport."""
from pathlib import Path
import struct, subprocess, sys
import numpy as np

bin_dir=Path(sys.argv[1])
def packets(ver,pcm,gain=1,mode=1,speaker=3):
    assert len(pcm)%48==0 and pcm.shape[1]==4
    stream=subprocess.run([str(bin_dir/ver),str(gain),str(mode),str(speaker)],
                      input=pcm.astype('<i2').tobytes(),stdout=subprocess.PIPE,check=True).stdout
    pos=0
    data=[]
    headers=[]
    while pos<len(stream):
        t,n=struct.unpack_from('<IH',stream,pos)
        pos+=6
        p=stream[pos:pos+n]
        pos+=n
        start={0x32:10,0x36:13,0x39:12}[p[0]]
        assert n=={0x32:142,0x36:398,0x39:547}[p[0]] and len(p)==n
        assert p[start-1]==64 and p[start-2]==(0x92 if mode else 0xd2)
        end=start+(64 if mode else 128)
        headers.append((t,p[:start]+p[end:]))
        data.append(p[start:end])
    assert pos==len(stream)
    return headers,np.frombuffer(b''.join(data),dtype=np.int8).reshape(-1,2).astype(float)

def pair(pcm,gain=1,mode=1,speaker=3):
    a,old=packets('base',pcm,gain,mode,speaker)
    b,new=packets('h1',pcm,gain,mode,speaker)
    assert a==b and old.shape==new.shape
    return a,old,new

def ramp_inputs():
    # Each PCM value reaches the resampler at an exact 16:1 phase.
    src=np.arange(-32768,32768,dtype=np.int32)
    stereo=np.column_stack([src,src[::-1]])
    stereo=np.pad(stereo,((0,128),(0,0)),mode='edge')
    pcm=np.zeros((len(stereo)*16,4),dtype=np.int16)
    pcm[:,2:]=np.repeat(stereo,16,axis=0)
    return pcm,stereo

def error(x):return np.mean(x*x)**0.5

pcm,ref=ramp_inputs()
for gain in (1.,1.25,1.5,2.):
    packets_a,old,new=pair(pcm,gain)
    target=ref*127./32768*gain
    np.testing.assert_array_equal(old,np.clip(np.trunc(target),-128,127))
    np.testing.assert_array_equal(new,np.clip(np.sign(target)*np.floor(abs(target)+0.5),-128,127))
    assert np.all(abs(new-target)<=abs(old-target))
    if gain==1:
        x=ref[:65536,0]
        for name,y in [('base',old),('h1',new)]:
            q=y[:65536,0]
            e=q-target[:65536,0]
            print(f'{name:5} first_nonzero={x[(q!=0)&(x>0)].min()} zero_codes={np.sum(q==0)} max_error={abs(e).max():.6f} rms_error={error(e):.6f}')
        d=error(new[:65536]-target[:65536])/error(old[:65536]-target[:65536])
        print(f'RMS error reduction={(1-d)*100:.4f}% ({20*np.log10(d):.4f} dB)')
print('Exact quantizer, both channels, all 65536 input codes at gain 1, 1.25, 1.5 and 2 OK')
# 16 s, integer number of single and double packets. Clock advances by USB tick.
rng=np.random.default_rng(71546)
raw=rng.integers(-29000,29001,(16*48000,4),dtype=np.int16)
for mode in (1,0):
    for speaker in (3,0):
        frames,a,b=pair(raw,1,mode,speaker)
        assert len(a)==16*3000
        expected_id=0x32 if speaker==3 else (0x36 if mode else 0x39)
        assert all(p[0]==expected_id for t,p in frames)
        ticks=np.array([t for t,p in frames])
        np.testing.assert_array_equal(ticks,np.ceil(np.arange(1,len(ticks)+1)*(512 if mode else 1024)/48))
        target=raw[::16,2:]* (127./32768)
        assert np.all(abs(b-target)<=0.5)
        print(f'id=0x{expected_id:02x} mode={mode} matched ticks + headers={len(frames)} first_ms={ticks[0]} gaps_ms={np.unique(np.diff(ticks))}')
# Periodic tones: near-silence, regular signal, and a pair of aliased signals.
def tone(f,peak):
    src=np.zeros((48000*2,4),np.int16)
    src[:,2]=np.rint(np.sin(2*np.pi*f*np.arange(len(src))/48000)*peak)
    _,a,b=pair(src)
    assert (a[:,1]==0).all() and (b[:,1]==0).all()
    return a[:3000,0],b[:3000,0],src[:48000:16,2]*(127./32768)
for p in (100,200,500,2000,16000):
    a,b,target=tone(80,p)
    print(f'80Hz peak={p:5d} nonzero samples old={np.count_nonzero(a):4d} new={np.count_nonzero(b):4d} RMS error={error(a-target):.6f} -> {error(b-target):.6f}')
lo=tone(80,8192)
hi=tone(3080,8192)
for a,b in zip(lo,hi): np.testing.assert_array_equal(a,b)
print('80 Hz vs. 3080 Hz at 8192 peak, equal outputs in both builds (aliasing).')
pcm=raw.copy()
pcm[:,:2]=0
pcm[48000:3*48000]=0
pcm[6*48000:9*48000]=0
pcm[13*48000:]=0
for mode in (1,0):
    matched,a,b=pair(pcm,1,mode)
    assert max(np.diff([t for t,p in matched]))>2400
    print(f'Silence gating, mode={mode}, identical packet timing and headers for {len(matched)} packets.')
print('PASS. Synthetic digital input only, no physical USB/BT or actuator timing.')
