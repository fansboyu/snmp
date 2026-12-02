const idSchema = { type: 'object', required: ['id'], properties: {
  id: { type: 'string', pattern: '^[1-9][0-9]{0,17}$' }
} }

export async function probeRoutes(app) {
  app.get('/', async () => (await app.db.query(`
    select t.id,t.name,t.kind,t.target,t.enabled,t.agent_id,t.interval_seconds,t.timeout_seconds,t.expected_status,
      t.due_at,t.active_event_id,r.status as last_status,r.reason,r.duration_ms,r.checked_at,r.details,
      case when not t.enabled then 'disabled'
        when a.heartbeat_at is null or a.heartbeat_at<now()-interval '60 seconds' then 'agent_unavailable'
        when r.checked_at is null then 'pending'
        when r.checked_at < now()-make_interval(secs=>2*t.interval_seconds+t.timeout_seconds) then 'stale'
        else r.status end as status
    from probe_targets t left join probe_agents a on a.id=t.agent_id
    left join lateral (select status,reason,duration_ms,checked_at,details from probe_results
      where target_id=t.id order by checked_at desc,id desc limit 1) r on true
    order by t.id desc`)).rows)

  app.post('/', { schema: { body: {
    type: 'object', required: ['name','kind','target','interval_seconds','timeout_seconds'], additionalProperties: false,
    properties: {
      name: { type:'string', minLength:1, maxLength:100 },
      kind: { enum:['http','icmp'] },
      target: { type:'string', minLength:1, maxLength:2048 },
      interval_seconds: { type:'integer', minimum:30, maximum:86400 },
      timeout_seconds: { type:'integer', minimum:2, maximum:20 },
      expected_status: { type:'integer', minimum:100, maximum:599, default:200 }
    }
  } } }, async (request,reply) => {
    const {name,kind,target,interval_seconds,timeout_seconds,expected_status} = request.body
    let valid = !/\s/.test(target) && name.trim().length > 0
    if (kind === 'http') {
      try {
        const url = new URL(target)
        valid &&= ['http:','https:'].includes(url.protocol) && !url.username && !url.password && !url.hash
      } catch { valid = false }
    } else {
      valid &&= target.length <= 253 && /^[a-zA-Z0-9.:-]+$/.test(target)
    }
    if (!valid) return reply.code(400).send({message:'请输入有效的拨测目标和名称'})
    const result = await app.db.query(`insert into probe_targets(name,kind,target,interval_seconds,timeout_seconds,expected_status)
      values($1,$2,$3,$4,$5,$6) returning id`,[name.trim(),kind,target,interval_seconds,timeout_seconds,expected_status])
    return reply.code(201).send(result.rows[0])
  })

  app.get('/:id/results',{schema:{params:idSchema}},async (request) => (await app.db.query(`
    select id,status,reason,duration_ms,checked_at,details from probe_results
    where target_id=$1 order by checked_at desc,id desc limit 120`,[request.params.id])).rows)

  app.patch('/:id',{schema:{params:idSchema,body:{type:'object',required:['enabled'],additionalProperties:false,
    properties:{enabled:{type:'boolean'}}}}},async(request,reply)=>{
    const client = await app.db.connect()
    try {
      await client.query('begin')
      const result = await client.query(`update probe_targets set enabled=$2,due_at=now(),
        consecutive_failures=0,consecutive_successes=0 where id=$1 returning active_event_id`,[request.params.id,request.body.enabled])
      if (!result.rowCount) {
        await client.query('rollback')
        return reply.code(404).send({message:'拨测任务不存在'})
      }
      if (!request.body.enabled && result.rows[0].active_event_id) {
        await client.query(`update alert_events set status='resolved',resolved_at=now(),last_seen_at=now(),resolution_source='manual'
          where id=$1 and status='active'`,[result.rows[0].active_event_id])
        await client.query('update probe_targets set active_event_id=null where id=$1',[request.params.id])
      }
      await client.query('commit')
      return {enabled:request.body.enabled}
    } catch(error) {
      await client.query('rollback')
      throw error
    } finally { client.release() }
  })

  app.post('/:id/run',{schema:{params:idSchema}},async(request,reply)=>{
    const result=await app.db.query('update probe_targets set due_at=now() where id=$1 and enabled returning id',[request.params.id])
    if (!result.rowCount) return reply.code(404).send({message:'拨测任务不存在或已停用'})
    return reply.code(202).send({queued:true})
  })
}
