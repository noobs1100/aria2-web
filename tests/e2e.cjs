const {chromium}=require('playwright')
const fs=require('node:fs'),http=require('node:http'),cp=require('node:child_process'),assert=require('node:assert/strict')
const root=fs.mkdtempSync('/tmp/aria-web-test-')
const source=http.createServer((req,res)=>{
 if(req.url==='/sample.zip'){
  const archive=Buffer.from('UEsDBBQAAAAIANSDkF10RKWRGAAAABYAAAAQAAAAbmVzdGVkL2hlbGxvLnR4dMtIzcnJV0grys9VKMlIVUgsSs7ILEsFAFBLAQIUAxQAAAAIANSDkF10RKWRGAAAABYAAAAQAAAAAAAAAAAAAACAAQAAAABuZXN0ZWQvaGVsbG8udHh0UEsFBgAAAAABAAEAPgAAAEYAAAAAAA==','base64')
  res.writeHead(200,{'Content-Length':archive.length,'Content-Type':'application/zip'})
  res.end(archive)
  return
 }
 const size=req.url.includes('small')?4096:8*1024*1024
 res.writeHead(200,{'Content-Length':size,'Content-Type':'application/octet-stream'})
 const chunk=Buffer.alloc(4096,65)
 let sent=0
 const timer=setInterval(()=>{res.write(chunk);sent+=chunk.length;if(sent>=size){clearInterval(timer);res.end()}},10)
 res.on('close',()=>clearInterval(timer))
})
let app,browser
async function stop(){
 if(app&&app.exitCode===null){app.kill();await new Promise(resolve=>app.once('exit',resolve))}
}
async function start(){
 app=cp.spawn(process.env.AW_BINARY||'./aria2-web',['-dir',root+'/files','-config',root+'/config','-listen','127.0.0.1:18548'],{env:{...process.env,ARIA2_WEB_PASSWORD:'test'},stdio:'ignore'})
 await wait(async()=>{try{return (await fetch('http://127.0.0.1:18548/healthz')).ok}catch{return false}})
}
async function wait(fn){for(let n=0;n<80;n++){if(await fn())return;await new Promise(r=>setTimeout(r,200))}throw Error('Timeout: '+fn)}
async function main(){
 await new Promise(r=>source.listen(0,'127.0.0.1',r))
 const url='http://127.0.0.1:'+source.address().port
 await start()
 browser=await chromium.launch({executablePath:process.env.CHROME,args:['--no-sandbox']})
 const p=await browser.newPage({httpCredentials:{username:'admin',password:'test'},colorScheme:'dark',viewport:{width:390,height:844}})
 p.setDefaultTimeout(12000)
 p.on('pageerror',e=>{throw e})
 p.on('dialog',d=>d.accept(d.type()==='prompt'?'64':undefined))
 await p.goto('http://127.0.0.1:18548')
 const click=s=>p.locator(s).first().click(),fill=(s,v)=>p.fill(s,v)
 const api=(action,extra={})=>p.evaluate(([a,e])=>api(a,null,null,null,e),[action,extra])
 await click('#settings summary');await fill('#globalRate','1024');await fill('#concurrent','1');await fill('#rules','bin,dat = Books');await click('#apply')
 await wait(async()=> (await api('settings')).concurrent===1)
 await fill('#url',url+'/first.bin\n'+url+'/second.dat');await click('main > form button')
 await wait(async()=>{const [a,b]=await api('list');return a.length===1&&b.length===1&&+a[0].completedLength>0&&a[0].dir.endsWith('/Books')})
 await click('[data-action=limit]')
 await click('#selectAll');await click('[data-bulk=pause]')
 await wait(async()=> (await api('list'))[1].filter(t=>t.status==='paused').length===2)
 await p.waitForFunction(()=>!busy&&tasks.every(t=>t.status==='paused'))
 await p.locator('tr').filter({hasText:'first.bin'}).locator('input').check();await click('[data-bulk=unpause]')
 await wait(async()=> (await api('list'))[2].some(t=>t.status==='error'&&+t.completedLength>0))
 await click('[data-action=restart]')
 await wait(async()=> (await api('list')).flat().some(t=>t.files[0].path.includes('-restart-')&&t.status==='active'))
 await p.waitForFunction(()=>!busy&&tasks.length===3)
 await click('#selectAll');await click('[data-bulk=remove]')
 await wait(async()=> (await api('list')).flat().every(t=>t.status==='removed'))
 await p.waitForFunction(()=>!busy)
 await click('main > details summary');await fill('#filename','renamed.dat');await fill('#url',url+'/small');await click('main > form button')
 await wait(()=>fs.existsSync(root+'/files/Books/renamed.dat')&&fs.statSync(root+'/files/Books/renamed.dat').size===4096)
 await p.waitForFunction(()=>!busy)
 await fill('#filename','');await fill('#url',url+'/sample.zip');await click('main > form button')
 await click('[data-action=openZIP]')
 await p.waitForFunction(()=>!document.querySelector('#submitZIP').disabled)
 assert.equal(await p.inputValue('#zipFolder'),'sample')
 await click('#zipContents summary')
 assert.equal(await p.locator('#zipNames li').textContent(),'nested/hello.txt')
 await click('#submitZIP')
 await p.waitForFunction(()=>document.querySelector('#zipStatus').textContent==='Extracted to sample')
 assert.equal(fs.readFileSync(root+'/files/sample/nested/hello.txt','utf8'),'hello from the archive')
 assert(fs.existsSync(root+'/files/sample.zip'))
 await click('#submitZIP')
 await p.waitForFunction(()=>document.querySelector('#zipStatus').textContent.includes('already exists'))
 await fill('#zipFolder','Books/unpacked');await click('#submitZIP')
 await p.waitForFunction(()=>document.querySelector('#zipStatus').textContent==='Extracted to Books/unpacked')
 assert.equal(fs.readFileSync(root+'/files/Books/unpacked/nested/hello.txt','utf8'),'hello from the archive')
 await click('#closeZIP')
 await stop();await start();await p.reload()
 assert.equal((await api('settings')).speed,1024)
 assert(!fs.existsSync(root+'/files/.aria2-session'))
 assert(fs.existsSync(root+'/config/.aria2-session'))
 console.log('Browser, queue, range recovery, rename, routing, ZIP extraction and restart passed')
}
main().catch(e=>{console.error(e);process.exitCode=1}).finally(async()=>{if(browser)await browser.close();await stop();source.close();fs.rmSync(root,{recursive:true,force:true})})
