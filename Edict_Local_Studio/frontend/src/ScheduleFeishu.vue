<script setup lang="ts">
import {ref,onMounted,computed} from 'vue'
import * as Desk from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/service'
import type {ReminderRules} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/app/models'
import type {ScheduleDelivery} from '../bindings/github.com/WenYouKnight/edict-local-studio/internal/store/models'

const config=ref({configured:false,appId:'',openId:''})
const appId=ref(''),secret=ref(''),openId=ref('')
const rules=ref<ReminderRules>(),logs=ref<ScheduleDelivery[]>([])
const busy=ref(false),error=ref(''),message=ref(''),logError=ref('')
const dirty=computed(()=>!!secret.value||appId.value!==config.value.appId||openId.value!==config.value.openId)
const emit=defineEmits<{threshold:[days:number]}>()
async function loadLogs(){
 try{logs.value=await Desk.ScheduleDeliveries();logError.value=''}catch(e){logError.value=String(e)}
}
async function run(action:()=>Promise<string>){
 if(busy.value)return
 busy.value=true;error.value='';message.value=''
 try{message.value=await action()}catch(e){error.value=String(e)}
 finally{await loadLogs();busy.value=false}
}
async function load(){
 await run(async()=>{
  rules.value=await Desk.ReminderSettings()
  emit('threshold',rules.value.staleDays)
  config.value=await Desk.FeishuStatus()
  appId.value=config.value.appId;openId.value=config.value.openId
  return ''
 })
}
onMounted(load)
function save(){
 run(async()=>{
  await Desk.SaveFeishuConfig(appId.value,secret.value,openId.value)
  secret.value=''
  config.value={configured:true,appId:appId.value,openId:openId.value}
  return '已加密保存，请发送测试私聊并检查本人飞书。'
 })
}
function saveRules(){
 run(async()=>{
  if(!rules.value)return ''
  await Desk.SaveReminderSettings(rules.value)
  emit('threshold',rules.value.staleDays)
  return '提醒规则已保存，下次检查时生效。'
 })
}
function test(){run(async()=>{await Desk.TestFeishu();return '测试私聊已发出，请在飞书确认。'})}
function retry(){run(async()=>{const n=await Desk.RetryScheduleReminders();return n?'已补发 '+n+' 条提醒':'当前无符合已保存规则的待发提醒。'})}
</script>
<template>
 <div class="settings">
 <h3>飞书私聊 · {{config.configured?'已保存配置':'尚未配置'}}</h3>
 <p>所有项目共用一个收件人。只填写你本人的 Open ID，系统会向该 ID 发送项目、需求人、负责人和进度。</p>
 <p v-if="error" class="error" role="alert">{{error}} <button class="text-button" @click="load" :disabled="busy">重新读取</button></p>
 <p role="status" v-if="message">{{message}}</p>
   <details class="feishu-guide" :open="!config.configured"><summary>配置教程 · 从创建应用到收到私聊</summary><div class="feishu-flow" aria-label="飞书配置步骤流程"><div><span>1</span><b>创建自建应用</b><small>飞书开放平台</small></div><i>→</i><div><span>2</span><b>准备三项信息</b><small>App ID、Secret、Open ID</small></div><i>→</i><div><span>3</span><b>填写并测试</b><small>收到测试私聊即完成</small></div></div>
<ol>
<li><b>创建企业自建应用。</b>打开<a href="https://open.feishu.cn/app" target="_blank" rel="noreferrer">飞书开放平台应用管理</a>，登录你的飞书企业，选择“创建企业自建应用”。名称可填“Edict 项目提醒”。</li>
<li><b>获取 App ID 和 App Secret。</b>进入应用详情的“凭证与基础信息”，复制这两项。App Secret 相当于密码，只填在本页，不要发给其他人。它保存在本机并加密，不会回显。</li>
<li><b>启用机器人并授权发消息。</b>在“添加应用能力”或“应用能力”里添加“机器人”。打开“权限管理”，搜索并开通 <code>im:message:send_as_bot</code>。在“版本管理与发布”创建版本并发布。应用可用范围需包含你本人，若权限、发布或范围需要审批，请联系企业管理员。</li>
<li><b>获取本人 Open ID。</b>打开<a href="https://open.feishu.cn/api-explorer" target="_blank" rel="noreferrer">飞书 API Explorer</a>，在左侧搜索“发送消息”并打开接口。选择刚创建的应用，在右侧“请求参数 / Query Parameters”把 <code>receive_id_type</code> 设为 <code>open_id</code>，点击旁边的“选择用户 / Select Member”，选中你本人后点“复制成员 ID / Copy Member ID”。复制以 <code>ou_</code> 开头的值。Open ID 与应用相关，务必在刚创建的应用上下文里选择。</li>
<li><b>填写并验证。</b>把三项信息填入下方，点“加密保存”，再点“发送测试私聊”。只有你在飞书收到测试消息，才表示配置完成。若更换 App Secret，重新输入并保存即可。</li>
</ol><p class="schedule-muted"><b>页面对照：</b>App ID 和 App Secret 在“凭证与基础信息”；机器人和权限在“应用能力 / 权限管理”；本人 Open ID 在 API Explorer 的发送消息接口里通过“选择用户”复制。平台菜单名称可能略有差异。若提示权限不足，确认权限已开通且应用版本已发布；若提示机器人无法联系你，确认应用可用范围包含你，并在飞书里打开该应用机器人会话一次。</p><nav class="feishu-help-links"><a href="https://open.feishu.cn/document/home/develop-a-bot-in-5-minutes/create-an-app" target="_blank" rel="noreferrer">官方应用创建教程 ↗</a><a href="https://open.feishu.cn/document/faq/trouble-shooting/how-to-obtain-openid" target="_blank" rel="noreferrer">官方 Open ID 获取说明 ↗</a><a href="https://open.feishu.cn/document/server-docs/im-v1/message/create" target="_blank" rel="noreferrer">官方发送消息接口 ↗</a></nav></details>
 <fieldset :disabled="busy">
 <form @submit.prevent="save">
 <label>App ID<input required maxlength="160" v-model.trim="appId" placeholder="cli_…"></label>
 <label>App Secret<input required type="password" autocomplete="new-password" maxlength="512" v-model="secret" placeholder="保存后不回显"></label>
 <label>本人 Open ID<input required pattern="ou_.+" maxlength="200" v-model.trim="openId" placeholder="ou_…"></label>
 <button class="button primary">加密保存</button>
 <button type="button" class="button secondary" :disabled="dirty||!config.configured" @click="test">发送测试私聊</button>
 </form>
 <template v-if="rules">
 <h3>提醒规则</h3>
 <p>启动时和运行期间每 30 分钟检查一次。关机或退出期间暂停，下次启动按当前阶段补发。已完成事项不提醒。</p>
 <form @submit.prevent="saveRules">
 <label><input type="checkbox" v-model="rules.enabled">启用提醒</label>
 <label>发送方式<select v-model="rules.digest"><option :value="false">逐项提醒</option><option :value="true">每日一条汇总</option></select></label>
 <label v-if="rules.digest">本地时间（整点后首次检查）<input type="number" required min="0" max="23" v-model.number="rules.hour"></label>
 <label>提前天数<input required type="number" min="2" max="90" v-model.number="rules.leadDays"></label>
 <label>未更新天数（0 关闭）<input required type="number" min="0" max="90" v-model.number="rules.staleDays"></label>
 <div class="checks">
 <label v-if="rules.leadDays>3"><input type="checkbox" v-model="rules.threeDays">提前 3 天</label>
 <label><input type="checkbox" v-model="rules.tomorrow">提前 1 天</label>
 <label><input type="checkbox" v-model="rules.today">截止当天</label>
 <label><input type="checkbox" v-model="rules.overdue">逾期每天</label>
 <label><input type="checkbox" v-model="rules.blocked">受阻</label>
 <label><input type="checkbox" v-model="rules.review">待验收</label>
 </div>
 <button class="button primary">保存规则</button>
 </form>
 <p>逐项提醒每个到期阶段发一次，长期未更新每天检查。汇总包含当天符合条件的事项，无事项时不发送。</p>
 </template>
 <h3>最近 50 条发送记录</h3>
 <button class="text-button" @click="loadLogs">刷新记录</button>
 <button class="text-button" @click="retry" :disabled="!config.configured||dirty">按已保存规则重试未送达提醒</button>
 <p v-if="logError" class="error">{{logError}}</p>
 <p v-else-if="!logs.length">暂无发送记录</p>
 <div class="log" v-for="(entry,i) in logs" :key="i">
 <time>{{new Date(entry.attemptedAt).toLocaleString()}}</time><b>{{entry.title}}</b><span :class="{error:entry.failure}">{{entry.failure||'已发送'}}</span>
 </div>
 </fieldset>
 </div>
</template>
<style scoped>
.feishu-guide{margin:14px 0 16px;padding:13px 15px;border:1px solid #e4ecec;border-radius:12px;background:#f8fbfa}
.feishu-guide summary{font-size:13px;font-weight:700;color:#2b4b52;cursor:pointer}
.feishu-flow{display:flex;align-items:center;gap:8px;margin:14px 0;padding:12px;border-radius:10px;background:#edf5f2}
.feishu-flow>div{display:grid;grid-template-columns:26px 1fr;column-gap:7px;align-items:center;flex:1;min-width:0}
.feishu-flow>div>span{grid-row:span 2;display:grid;place-items:center;width:24px;height:24px;border-radius:50%;background:#387b65;color:#fff;font-size:12px;font-weight:700}
.feishu-flow b{font-size:11px;color:#29474c}
.feishu-flow small{font-size:10px;color:#687d7c}
.feishu-flow>i{font-style:normal;color:#91aaa1}
.feishu-guide ol{padding-left:22px;margin:12px 0}
.feishu-guide li{padding:5px 0 5px 3px;font-size:12px;line-height:1.65;color:#435b62}
.feishu-guide a{color:#26735f;text-underline-offset:2px}
.feishu-guide code{padding:1px 4px;border-radius:4px;background:#eaf0ee;overflow-wrap:anywhere}
.feishu-help-links{display:flex;gap:12px;flex-wrap:wrap;margin-top:10px;font-size:11px}
@media(max-width:1000px){.feishu-flow{flex-direction:column;align-items:stretch}.feishu-flow>i{display:none}}
.settings{font-size:13px;line-height:1.6;color:#435b52}
h3{font-size:15px;margin:18px 0 6px}
p{margin:6px 0 12px}
fieldset{padding:0;margin:0;min-width:0;border:none}
form,.checks,.log{display:flex;align-items:end;gap:12px;flex-wrap:wrap}
label{display:flex;align-items:center;gap:5px}
label:has(input:not([type=checkbox])),label:has(select){flex-direction:column;align-items:stretch}
input,select{border:1px solid var(--line);border-radius:8px;background:white;padding:8px;accent-color:var(--green)}
input[type=number]{width:100px}
.log{border-top:1px solid var(--line);padding:9px 0}
.log span{margin-left:auto}
.error{color:#a53b29}
</style>
