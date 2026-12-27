import {test} from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import vm from 'node:vm'
const script = name=>readFileSync(new URL('./public/'+name,import.meta.url),'utf8')

test('restoring the login screen only checks approval and preserves the URL',async()=>{
  let status=401
  const actions=[], redirects=[]
  const listen=(name,action)=>actions[name]=action
  const href='https://photos.example/photos/19?year=2020'
  vm.runInNewContext(script('resume.js'),{
    document:{addEventListener:listen},window:{addEventListener:listen},
    location:{href,replace:url=>redirects.push(url)},
    fetch:async(path,options)=>{
      assert.equal(path,'/api/v1/session')
      assert.equal(options.method,undefined)
      return {status}
    }
  })
  await new Promise(resolve=>setImmediate(resolve))
  assert.deepEqual(redirects,[])
  status=204
  await actions.visibilitychange()
  assert.deepEqual(redirects,[href])
})

function worker(){
  const stores=new Map(), listeners={}
  const origin='https://photos.example'
  const state={key:'one',status:200,now:1000,down:false}
  const caches={
    keys:async()=>[...stores.keys()],
    delete:async name=>stores.delete(name),
    async open(name){
      if(!stores.has(name))stores.set(name,new Map())
      const items=stores.get(name)
      return {keys:async()=>[...items.keys()],delete:async key=>items.delete(key),
        put:async(k,v)=>items.set(k,v),match:async k=>items.get(k)?.clone()}
    }
  }
  vm.runInNewContext(script('sw.js'),{
    self:{location:{origin},addEventListener:(name,fn)=>listeners[name]=fn},
    caches,URL,Response,Date:{now:()=>state.now},
    fetch:async request=>{
      if(state.down)throw Error('offline')
      const headers={'X-Piktjure-Cache':state.key,'X-Piktjure-Expires':state.expires || '10'}
      if(request==='/api/v1/session')return new Response(null,{status:204,headers})
      if(state.login)return new Response('login',{headers:{'X-Piktjure-Login':'1'}})
      return new Response(request.url,{headers,status:state.status})
    }
  })
  state.message=async data=>{
    let result,done
    listeners.message({data,ports:[{postMessage:value=>result=value}],waitUntil:p=>done=p})
    await done
    return result.enabled
  }
  state.get=async(path,method='GET')=>{
    let response
    const tasks=[]
    listeners.fetch({
      request:{url:origin+path,method,headers:new Headers(),mode:path.startsWith('/photos')?'navigate':'cors',signal:{}},
      respondWith:p=>response=p,waitUntil:p=>tasks.push(p)
    })
    const value=await response
    await Promise.all(tasks)
    return value
  }
  return state
}
const thumb='/api/v1/photos/1/thumb'
test('offline storage is opt-in and excludes originals, streams, EXIF and pending images',async()=>{
  const w=worker()
  assert.equal(await w.message('status'),false)
  for(const path of ['/api/v1/events','/api/v1/photos/1/original','/api/v1/photos/1/video','/api/v1/photos/1/exif'])assert.equal(await w.get(path),undefined)
  assert.equal(await w.message('enable'),true)
  await w.get('/photos')
  await w.get(thumb)
  w.status=202
  await w.get('/api/v1/photos/2/thumb')
  w.down=true
  assert.match(await (await w.get('/photos/1')).text(),/photos$/)
  assert.match(await (await w.get(thumb)).text(),/thumb$/)
  await assert.rejects(w.get('/api/v1/photos/2/thumb'),/offline/)
  w.now=11000
  await assert.rejects(w.get(thumb),/offline/)
})
test('HTTP errors never fall back, sign-out, revocation and session changes clear storage',async()=>{
  for(const action of ['logout','clear','401','login','new']){
    const w=worker()
    await w.message('enable')
    await w.get(thumb)
    w.status=403
    assert.equal((await w.get(thumb)).status,403)
    w.status=200
    if(action==='logout')await w.get('/logout','POST')
    if(action==='clear')await w.message('clear')
    if(action==='401'){w.status=401;await w.get(thumb)}
    if(action==='login'){
      w.login=true
      await w.get('/photos')
      assert.equal(await w.message('status'),true)
      w.login=false
      w.status=401
      await w.get('/api/v1/session')
    }
    if(action==='new'){w.key='two';await w.get('/photos')}
    assert.equal(await w.message('status'),false,action)
    w.down=true
    await assert.rejects(w.get(thumb),/offline/)
  }
})
test('a long scroll evicts older previews and retains startup preferences',async()=>{
  const w=worker()
  await w.message('enable')
  await w.get('/api/v1/display')
  for(let id=1;id<=35;id++)await w.get('/api/v1/photos/'+id+'/preview')
  w.down=true
  await assert.rejects(w.get('/api/v1/photos/1/preview'),/offline/)
  assert.equal((await w.get('/api/v1/photos/35/preview')).status,200)
  assert.equal((await w.get('/api/v1/display')).status,200)
})
test('a renewed session keeps existing offline copies until the new expiry',async()=>{
  const w=worker()
  await w.message('enable')
  await w.get(thumb)
  w.expires='20'
  await w.get('/photos')
  w.down=true
  w.now=11000
  assert.equal((await w.get(thumb)).status,200)
  w.now=21000
  await assert.rejects(w.get(thumb),/offline/)
})
