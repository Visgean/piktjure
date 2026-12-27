import React, {useEffect, useState} from 'react'

const supported = window.isSecureContext && 'serviceWorker' in navigator && 'caches' in window

async function offline(action: 'enable'|'clear'|'status'): Promise<boolean> {
  if (!supported) return false
  if (action === 'enable') {
    await navigator.serviceWorker.register('/sw.js', {updateViaCache:'none'})
  } else if (!navigator.serviceWorker.controller) return false
  const registration = await navigator.serviceWorker.ready
  return new Promise((resolve,reject) => {
    const channel = new MessageChannel()
    const timeout = setTimeout(()=>reject(Error('Offline storage unavailable')), 12000)
    channel.port1.onmessage = ({data}) => {
      clearTimeout(timeout)
      channel.port1.close()
      if (data.error) reject(Error('Offline storage unavailable'))
      else resolve(data.enabled)
    }
    registration.active!.postMessage(action,[channel.port2])
  })
}

export function DeviceSettings(){
  const [enabled,setEnabled] = useState(false)
  const [busy,setBusy] = useState(true)
  const [error,setError] = useState(false)
  const installed = matchMedia('(display-mode: standalone)').matches || (navigator as Navigator & {standalone?:boolean}).standalone
  async function update(action: 'enable'|'clear'|'status'){
    setBusy(true)
    setError(false)
    try {
      setEnabled(await offline(action))
      if(action==='enable') location.reload()
    } catch {setError(true)}
    finally {setBusy(false)}
  }
  useEffect(()=>{void update('status')},[])
  return <section className="preferences">
    <h2>This device</h2>
    {!installed && <p>On iPhone, open Piktjure in Safari, tap Share, then Add to Home Screen and choose Open as Web App.</p>}
    {supported ? <label className="line screenshot-setting">
      <div><strong>Browse offline</strong><small>Save recently viewed thumbnails, previews and library details on this device. Enable only on a trusted device. Turning this off clears saved copies.</small></div>
      <input type="checkbox" role="switch" checked={enabled} disabled={busy} onChange={()=>void update(enabled?'clear':'enable')}/>
    </label> : <p>Offline browsing requires HTTPS and service worker support.</p>}
    {error && <p role="alert">Could not access offline storage. Check your connection and browser settings.</p>}
  </section>
}

export function Connection(){
  const [online,setOnline] = useState(navigator.onLine)
  useEffect(()=>{
    const update=()=>{
      setOnline(navigator.onLine)
      if (navigator.onLine && !document.hidden) {
        void fetch('/api/v1/session',{cache:'no-store'}).then(response=>{
          if(response.status===401) location.reload()
        }).catch(()=>{})
      }
    }
    document.addEventListener('visibilitychange',update)
    window.addEventListener('pageshow',update)
    window.addEventListener('online',update)
    window.addEventListener('offline',update)
    return ()=>{
      document.removeEventListener('visibilitychange',update)
      window.removeEventListener('pageshow',update)
      window.removeEventListener('online',update)
      window.removeEventListener('offline',update)
    }
  },[])
  return online ? null : <div className="offline-note" role="status">Offline · Saved items only</div>
}
