/** The ordinary command owns the same embedded application as the desktop. */
import {spawn} from 'node:child_process';import{fileURLToPath}from'node:url';
const args=process.argv.slice(2);if(args.some(x=>x.startsWith('--')))throw Error('旧独立服务启动参数已退役；请使用本应用 Library 入口，不初始化替代存储。');
const child=spawn(process.execPath,[fileURLToPath(new URL('./local-source.mjs',import.meta.url)),...args],{stdio:'inherit',env:process.env});process.exitCode=await new Promise((ok,fail)=>{child.once('error',fail);child.once('exit',code=>ok(code??1))});
