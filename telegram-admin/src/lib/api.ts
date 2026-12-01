export interface Overview { users:number; active:number; blocked:number; trial:number; pending_orders:number; rejected_orders:number; searches_today:number }
export interface User { id:string; username:string; first_name:string; last_name:string; phone:string; email:string; plan:string; approved:boolean; blocked:boolean; active:boolean; daily_limit:number; used_today:number; expires_at:string|null; created_at:string; pending_orders:number }
export interface Plan { name:string; price_inr:number; daily_limit:number; days:number; active:boolean; users?:number }
export interface Order { id:string; user_id:string; username:string; plan:string; amount_paise:number; daily_limit:number; days:number; status:string; reference:string; reviewing:boolean; created_at:string; current_plan:string; current_expires_at:string|null; current_active:boolean }
export interface Search { id:string; user_id:string; username:string; kind:string; query:string; outcome:string; result_count:number|null; created_at:string; report_available:boolean }
export interface Audit { admin_id:string; action:string; target:string; detail:string; created_at:string }
export interface Page<T> { items:T[]; has_more:boolean }
const csrf = () => document.cookie.split('; ').find((v)=>v.startsWith('bot_admin_csrf='))?.split('=').slice(1).join('=') || '';
export async function api<T>(path:string,options:RequestInit={}):Promise<T>{
 const method=options.method||'GET'; const headers=new Headers(options.headers);if(method!=='GET'){headers.set('Content-Type','application/json');headers.set('X-CSRF-Token',decodeURIComponent(csrf()));}
 const response=await fetch('/admin-api/'+path,{...options,headers,credentials:'same-origin',cache:'no-store'});
 const body=await response.json().catch(()=>({error:'The server returned an unexpected response.'}));
 if(!response.ok) throw new Error(body.error||'The request failed. Please try again.');
 return body as T;
}
export function ist(value:string|null){if(!value)return '—';return new Intl.DateTimeFormat('en-IN',{dateStyle:'medium',timeStyle:'short',timeZone:'Asia/Kolkata'}).format(new Date(value))+' IST'}
export function inr(value:number){return new Intl.NumberFormat('en-IN',{style:'currency',currency:'INR',maximumFractionDigits:2}).format(value)}
