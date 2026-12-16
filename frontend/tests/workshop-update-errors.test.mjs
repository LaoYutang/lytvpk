import assert from 'node:assert/strict';
import test from 'node:test';
import { setAPILineState } from '../src/js/core/api-line.js';
import { createWorkshopChecks } from '../src/js/features/update/workshop-check.js';

function harness(mode) {
  const notices = [], notifications = [], opened = [], saved = [];
  const config = { lastUpdateCheckTime: 'preserved', workshopUpdateCheckEnabled: true, workshopMetaEnabled: true };
  let response = { failed_count: 1, first_error: '主线路请求失败（HTTP 500），请稍后重试', total_updates: 0, line: 'primary' };
  let calls = 0, refreshes = 0, result, directory = 'D:/addons';
  const checks = createWorkshopChecks({
    getConfig: () => config,
    saveConfig(value) { Object.assign(config, value); saved.push(value); },
    directory: () => directory,
    async check() {
      calls++;
      result = await (typeof response === 'function' ? response() : response);
      return result;
    },
    async refresh() {
      refreshes++;
      return { count: result?.total_updates ?? 0, ignored: [], available: [] };
    },
    showUpdates(message) { opened.push(message); },
    notify(...args) { notifications.push(args); },
    showError(options) { notices.push(options); },
  });
  return {
    run: mode === 'manual' ? checks.manual : checks.scheduled, checks, notices, notifications, opened, saved, config,
    setResponse(value) { response = value; }, setDirectory(value) { directory = value; },
    get calls() { return calls; }, get refreshes() { return refreshes; },
  };
}

for (const mode of ['manual', 'scheduled']) {
  test(`${mode}: unavailable workshop items finish the check with a counted notice`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    h.setResponse({ failed_count: 0, total_updates: 0, unavailable_count: 2, line: 'primary' });
    await h.run();
    assert.equal(h.saved.length, 1);
    assert.equal(h.notices.length, 0);
    assert.match(h.notifications[0][0], /2 个工坊项目云端已失效，可能已被作者删除或设为私人/);
    assert.doesNotMatch(h.notifications[0][0], /所有Mod均为最新/);
  });

  test(`${mode}: mixed failures preserve distinct counts and last success`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    h.setResponse({ failed_count: 3, first_error: '主线路暂时不可用（HTTP 503）', total_updates: 2, unavailable_count: 4, line: 'primary' });
    await h.run();
    assert.equal(h.saved.length, 0);
    const message = mode === 'manual' ? h.opened[0] : h.notices[0].summary + h.notices[0].error;
    assert.match(message, /HTTP 503/);
    assert.match(message, /2 个Mod有更新.*4 个工坊项目云端已失效.*3 个本地 Mod 未能完成检查/);
    assert.equal(h.opened.length, mode === 'manual' ? 1 : 0);
  });

  test(`${mode}: partial failure keeps success time and awaits explicit retry`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    await h.run();
    assert.equal(h.calls, 1);
    assert.equal(h.config.lastUpdateCheckTime, 'preserved');
    assert.equal(h.saved.length, 0);
    assert.equal(h.notifications.length, 0);
    assert.equal(h.notices.length, 1);
    assert.equal(h.notices[0].title, '更新检查未完成');
    assert.match(h.notices[0].error, /HTTP 500/);
    assert.equal(h.notices[0].retryLabel, '重新检查');
    await Promise.resolve();
    assert.equal(h.calls, 1, 'no automatic retry');
    h.setResponse({ failed_count: 0, total_updates: 2, new_detected: 1, line: 'primary' });
    await h.notices[0].onRetry();
    assert.equal(h.calls, 2);
    assert.equal(h.saved.length, 1);
    assert.notEqual(h.config.lastUpdateCheckTime, 'preserved');
    assert.equal(h.opened.length, mode === 'manual' ? 1 : 0);
    assert.equal(h.notifications.length, 0);
  });

  test(`${mode}: bridge rejection shows persistent error without successful timestamp`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    const failure = new Error('主线路请求超时，请稍后重试');
    h.setResponse(() => { throw failure; });
    await h.run();
    assert.equal(h.notices.length, 1);
    assert.equal(h.notices[0].error, failure);
    assert.equal(h.saved.length, 0);
  });

  test(`${mode}: absent result cannot claim latest or save successful timestamp`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    h.setResponse(undefined);
    await h.run();
    assert.equal(h.notices.length, 1);
    assert.equal(h.saved.length, 0);
    assert.equal(h.notifications.length, 0);
  });

  test(`${mode}: ABA line changes suppress stale result and timestamp`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    const gate = Promise.withResolvers();
    h.setResponse(() => gate.promise);
    const pending = h.run();
    setAPILineState('backup');
    setAPILineState('primary');
    gate.resolve({ failed_count: 0, total_updates: 0, line: 'primary' });
    await pending;
    assert.equal(h.notices.length, 0);
    assert.equal(h.notifications.length, 0);
    assert.equal(h.saved.length, 0);
    assert.equal(h.opened.length, 0);
  });

  test(`${mode}: concurrent UI actions do not launch duplicate checks`, async () => {
    setAPILineState('primary');
    const h = harness(mode);
    const gate = Promise.withResolvers();
    h.setResponse(() => gate.promise);
    const first = h.run();
    const second = h.run();
    assert.equal(h.calls, 1);
    gate.resolve({ failed_count: 0, total_updates: 0, line: 'primary' });
    await Promise.all([first, second]);
    assert.equal(h.saved.length, 1);
  });
}

for (const setting of ['workshopUpdateCheckEnabled', 'workshopMetaEnabled']) {
  test(`scheduled: disabling ${setting} before the timer callback skips the check`, async () => {
    setAPILineState('primary');
    const h = harness('scheduled');
    h.config[setting] = false;
    await h.run();
    assert.equal(h.calls, 0);
    assert.equal(h.notices.length, 0);
    assert.equal(h.saved.length, 0);
    assert.equal(h.config.lastUpdateCheckTime, 'preserved');
  });

  for (const outcome of ['success', 'partial failure', 'bridge rejection']) {
    test(`scheduled: disabling ${setting} while awaiting ${outcome} suppresses feedback and success time`, async () => {
      setAPILineState('primary');
      const h = harness('scheduled');
      const gate = Promise.withResolvers();
      h.setResponse(() => gate.promise);
      const pending = h.run();
      assert.equal(h.calls, 1);
      h.config[setting] = false;
      if (outcome === 'bridge rejection') {
        gate.reject(new Error('工坊更新检查未启动，请先启用工坊信息与更新检测'));
      } else {
        gate.resolve(outcome === 'success'
          ? { failed_count: 0, total_updates: 0, new_detected: 0, line: 'primary' }
          : { failed_count: 1, total_updates: 0, first_error: '工坊更新检查未启动，请先启用工坊信息与更新检测', line: 'primary' });
      }
      await pending;
      await Promise.resolve();
      assert.equal(h.calls, 1, 'turning a feature off must not schedule a retry');
      assert.equal(h.notices.length, 0);
      assert.equal(h.notifications.length, 0);
      assert.equal(h.saved.length, 0);
      assert.equal(h.config.lastUpdateCheckTime, 'preserved');
    });
  }
}

test('enabling checks handles its own completion once on the selected line', async () => {
  setAPILineState('primary');
  const h = harness('scheduled');
  const result = { total_updates: 0, failed_count: 0, unavailable_count: 1, line: 'primary' };
  await h.checks.onComplete(result, false);
  await h.checks.onComplete({ ...result, line: 'backup' }, true);
  await h.checks.onComplete(result, true);
  assert.equal(h.refreshes, 1);
  assert.equal(h.notices.length, 0);
  assert.equal(h.notifications.length, 1);
  assert.match(h.notifications[0][0], /1 个工坊项目云端已失效/);
});

test('manual check with no updates shows just a toast', async () => {
  const h = harness('manual');
  h.setResponse({ total_updates: 0, failed_count: 0, line: 'primary' });
  await h.run();
  assert.equal(h.opened.length, 0);
  assert.deepEqual(h.notifications, [['检测完成，暂无可用更新', 'success']]);
});

test('manual check joins a pending background check and opens once', async () => {
  const h = harness('scheduled');
  const gate = Promise.withResolvers();
  h.setResponse(() => gate.promise);
  const pending = h.run();
  const next = h.checks.manual();
  gate.resolve({ failed_count: 0, total_updates: 2, line: 'primary' });
  await Promise.all([pending, next]);
  assert.equal(h.calls, 1);
  assert.equal(h.opened.length, 1);
});

test('changing folders before the result does not show updates for the previous folder', async () => {
  const h = harness('manual');
  const gate = Promise.withResolvers();
  h.setResponse(() => gate.promise);
  const pending = h.run();
  h.setDirectory('D:/other');
  gate.resolve({ failed_count: 0, total_updates: 2, line: 'primary' });
  await pending;
  assert.equal(h.saved.length, 0);
  assert.equal(h.opened.length, 0);
});
