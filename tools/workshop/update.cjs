// Developer-only. Use the signed-in Steam client to update an existing item.
// No creation or visibility changes. Run without --submit for a dry run.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { createHash } = require('node:crypto');

const app = 5105090;
const manifest = 'echo.workshop.json';
const [folder, mode, target, ...extra] = process.argv.slice(2);
assert(folder && ((!mode && !target) || (mode === '--submit' && /^[1-9]\d*$/.test(target))) && !extra.length,
    'Usage: node tools/workshop/update.cjs <content> [--submit <item-id>]');
const contentPath = fs.realpathSync(folder);

function inspect() {
    const data = JSON.parse(fs.readFileSync(path.join(contentPath, manifest), 'utf8'));
    assert.equal(data.id, 'echo.meikotag');
    assert.equal(data.title, 'MeikoTag');
    assert.match(data.version, /^\d+\.\d+\.\d+$/);
    assert.equal(data.gpui.entry, 'plugin.mjs');
    const allowed = new Set(['MeikoTag.exe', 'plugin.mjs', 'LICENSE', 'README.md',
        'GUIDE.md', 'PERFORMANCE.md', 'THIRD_PARTY.md', 'audio-formats.md']);
    const inventory = new Map(data.files.map(file => [file.path, file]));
    assert.equal(inventory.size, data.files.length);
    for (const name of allowed) assert(inventory.has(name), name);
    for (const name of fs.readdirSync(contentPath, { recursive: true })) {
        const local = path.join(contentPath, name);
        const stat = fs.lstatSync(local);
        if (name === 'licenses' && stat.isDirectory()) continue;
        assert(stat.isFile(), name);
        if (name === manifest) continue;
        const key = name.replaceAll('\\', '/');
        assert(allowed.has(key) || /^licenses\/[\w.-]+\.txt$/.test(key), key);
        const file = inventory.get(key);
        assert.equal(file?.size, stat.size, key);
        assert.equal(createHash('sha256').update(fs.readFileSync(local)).digest('hex'), file.sha256, key);
        inventory.delete(key);
    }
    assert.equal(inventory.size, 0);
    return data;
}

async function update() {
    const data = inspect();
    const steam = require('steamworks.js').init(app);
    assert.equal(steam.utils.getAppId(), app);
    const owner = steam.localplayer.getSteamId();
    const w = steam.workshop;
    const matches = [];
    for (let page = 1; ; page++) {
        const result = await w.getUserItems(page, owner.accountId, 0, 0, 1,
            { consumer: app }, { cachedResponseMaxAge: 0 });
        for (const item of result.items) {
            assert(item, 'Incomplete Steam item list');
            if (item.title === data.title) matches.push(item);
        }
        if (page * 50 >= result.totalResults) break;
    }
    if (matches.length === 0 && !mode) {
        console.log('Package verified. No existing MeikoTag item for this account.');
        return;
    }
    assert.equal(matches.length, 1, 'Expected exactly one owned MeikoTag item');
    const item = matches[0];
    assert.equal(item.creatorAppId, app);
    assert.equal(item.consumerAppId, app);
    assert.equal(item.owner.steamId64, owner.steamId64);
    assert.equal(item.banned, false);
    console.log('MeikoTag', data.version, 'Steam Workshop', String(item.publishedFileId));
    if (!mode) return;
    assert.equal(String(item.publishedFileId), target, 'Unexpected Workshop item');
    assert.deepEqual(inspect(), data);
    const receipt = await w.updateItem(item.publishedFileId, {
        contentPath, changeNote: 'MeikoTag ' + data.version,
    }, app);
    assert.equal(receipt.itemId, item.publishedFileId);
    assert(!receipt.needsToAcceptAgreement, 'Steam Workshop agreement required');
    console.log('Steam accepted the update.');
}

update().then(() => process.exit(0), error => {
    console.error(error.message);
    process.exit(1);
});
