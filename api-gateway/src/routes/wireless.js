const validId = (id) => typeof id === 'string' && /^[1-9]\d{0,18}$/.test(id) && BigInt(id) <= 9223372036854775807n

export async function wirelessRoutes(app) {
  app.patch('/controllers/:id', {
    schema: { body: { type: 'object', required: ['enabled'], additionalProperties: false, properties: { enabled: { type: 'boolean' } } } }
  }, async (request, reply) => {
    const { id } = request.params
    if (!validId(id)) return reply.code(400).send({ message: '无效设备 ID' })
    const result = await app.db.query(`
      insert into wireless_controllers(device_id, enabled)
      select id, $2 from devices where id=$1
      on conflict(device_id) do update set enabled=excluded.enabled
      returning enabled`, [id, request.body.enabled])
    if (!result.rows.length) return reply.code(404).send({ message: '设备不存在' })
    return result.rows[0]
  })

  app.get('/controllers/:id/aps', async (request, reply) => {
    const { id } = request.params
    if (!validId(id)) return reply.code(400).send({ message: '无效设备 ID' })
    const config = await app.db.query(`
      select coalesce(w.enabled,false) as enabled, d.enabled as device_enabled,
        w.checked_at, w.last_success_at, w.scan_status, w.scan_reason
      from devices d left join wireless_controllers w on w.device_id=d.id where d.id=$1`, [id])
    if (!config.rows.length) return reply.code(404).send({ message: '设备不存在' })
    const aps = await app.db.query(`
      with inventory as (
        select a.*, case
          when not c.enabled or not d.enabled or a.observed_at < now()-interval '7 minutes'
            or c.scan_status in ('failed','empty') then 'stale'
          when a.missing then 'not_seen'
          when a.operation_state=5 then 'online'
          when a.operation_state between 1 and 4 then 'joining'
          else 'unknown' end as state
        from wireless_aps a
        join wireless_controllers c on c.device_id=a.controller_id
        join devices d on d.id=a.controller_id
        where a.controller_id=$1
      ), evidence as (
        select a.id as ap_id, i.id as interface_id, 'lldp' as source, max(n.last_seen_at) as observed_at
        from inventory a join device_neighbors n
          on lower(n.remote_chassis_id) in (a.mac, replace(a.mac,':','')) and n.protocol='lldp' and not n.stale
            and n.last_seen_at > now()-interval '20 minutes'
        join device_interfaces i on i.id=n.local_interface_id
        group by a.id,i.id
        union all
        select a.id, i.id, 'fdb', max(f.observed_at)
        from inventory a join switch_mac_observations f
          on f.mac_address=a.mac and f.active and f.observed_at > now()-interval '30 minutes'
        join device_interfaces i on i.device_id=f.device_id and i.if_index=f.if_index
        group by a.id,i.id
        union all
        select id, interface_id, 'manual', null::timestamptz from inventory where interface_id is not null
      ), candidates as (
        select e.ap_id, e.interface_id, i.device_id, d.name as device_name,
          coalesce(nullif(i.if_name,''),nullif(i.if_descr,''),i.if_index::text) as interface_name,
          array_agg(distinct e.source order by e.source) as sources, max(e.observed_at) as observed_at
        from evidence e join device_interfaces i on i.id=e.interface_id join devices d on d.id=i.device_id
        where exists (select 1 from inventory a where a.id=e.ap_id and a.controller_id<>i.device_id)
        group by e.ap_id,e.interface_id,i.device_id,d.name,i.if_name,i.if_descr,i.if_index
      )
      select a.id,a.mac,a.name,host(a.management_ip) as management_ip,a.operation_state,
        case when a.state='online' then a.clients end as clients,
        a.observed_at,a.state,a.interface_id,
        coalesce((select jsonb_agg(jsonb_build_object('interface_id',p.interface_id::text,'device_id',p.device_id::text,
          'device_name',p.device_name,'interface_name',p.interface_name,'sources',p.sources,'observed_at',p.observed_at)
          order by ('manual'=any(p.sources)) desc, ('lldp'=any(p.sources)) desc,p.observed_at desc)
          from candidates p where p.ap_id=a.id),'[]'::jsonb) as candidates
      from inventory a order by a.name nulls last,a.mac`, [id])
    return { ...config.rows[0], aps: aps.rows }
  })

  app.patch('/aps/:id/port', {
    schema: { body: { type: 'object', required: ['interface_id'], additionalProperties: false, properties: {
      interface_id: { anyOf: [{ type: 'string' }, { type: 'null' }] }
    } } }
  }, async (request, reply) => {
    const { id } = request.params
    const { interface_id: port } = request.body
    if (!validId(id) || (port !== null && !validId(port))) return reply.code(400).send({ message: '无效 AP 或端口 ID' })
    const result = await app.db.query(`update wireless_aps a set interface_id=$2
      where a.id=$1 and ($2::bigint is null or exists (
        select 1 from device_interfaces i where i.id=$2 and i.device_id<>a.controller_id))
      returning id, interface_id`, [id, port])
    if (!result.rows.length) return reply.code(404).send({ message: 'AP 或端口不存在，或选择了 AC 自身端口' })
    return result.rows[0]
  })
}
