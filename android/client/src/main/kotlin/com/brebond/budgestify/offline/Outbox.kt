package com.brebond.budgestify.offline

import androidx.datastore.core.CorruptionException
import androidx.datastore.core.DataStore
import androidx.datastore.core.DataStoreFactory
import androidx.datastore.core.Serializer
import androidx.datastore.core.handlers.ReplaceFileCorruptionHandler
import com.brebond.budgestify.api.models.TransactionInput
import com.brebond.budgestify.api.models.TransferInput
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.ApiException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.time.Instant
import java.util.UUID

/**
 * A Transaction or a Transfer typed by the User and not yet recorded by the server (ADR 0024). [key] is its
 * Idempotency-Key, given once: sending it again never records it twice.
 */
@Serializable
data class WaitingEntry(
    val key: String,
    /** Whose it is: it is only ever sent with that User's session. */
    val owner: String,
    val typedAt: Long,
    val transaction: TransactionInput? = null,
    val transfer: TransferInput? = null,
    /** Sent at least once without an answer: the server may have recorded it, so it cannot change any more. */
    val maybeRecorded: Boolean = false,
    /** The server's error code when it refused the entry: the User corrects it or deletes it. */
    val refusal: String? = null,
) {
    val userId get() = owner.substringBefore('@')
    val server get() = owner.substringAfter('@')
}

/** The entries waiting to be sent, oldest first, in one file written atomically. */
class Outbox(private val store: DataStore<List<WaitingEntry>>, private val now: () -> Instant = Instant::now) {
    constructor(file: File, scope: CoroutineScope, now: () -> Instant = Instant::now) :
        this(
            DataStoreFactory.create(
                serializer = Entries,
                // Starting again empty is better than an app that no longer opens; what could not be read is kept beside.
                corruptionHandler = ReplaceFileCorruptionHandler { file.copyTo(File("$file.unreadable"), overwrite = true); emptyList() },
                scope = scope,
                produceFile = { file },
            ),
            now,
        )

    private val sending = Mutex()

    enum class Sent {
        /** Nothing left to send. */
        ALL,
        /** No answer, or not now: try again later. */
        LATER,
        /** The session ended: after the User signs in again. */
        SIGNED_OUT,
    }

    fun entries(owner: String): Flow<List<WaitingEntry>> = store.data.map { all -> all.filter { it.owner == owner } }

    /** What the same User typed when this server, or a copy of it, was reached at another address. */
    fun entriesElsewhere(owner: String): Flow<List<WaitingEntry>> = store.data.map { all -> all.filter { it.isElsewhere(owner) } }

    /** Gives those to [owner], under the same keys: what the server already has is not recorded twice. */
    suspend fun bring(owner: String) {
        sending.withLock { store.updateData { all -> all.map { if (it.isElsewhere(owner)) it.copy(owner = owner) else it } } }
    }

    private fun WaitingEntry.isElsewhere(of: String) = owner != of && userId == of.substringBefore('@')

    /** A form that may be found again after the app stopped gives its own [key]: saved twice, it is one entry. */
    suspend fun add(owner: String, transaction: TransactionInput, key: String = newKey()) = add(WaitingEntry(key, owner, now().toEpochMilli(), transaction = transaction))
    suspend fun add(owner: String, transfer: TransferInput, key: String = newKey()) = add(WaitingEntry(key, owner, now().toEpochMilli(), transfer = transfer))

    private suspend fun add(entry: WaitingEntry): WaitingEntry {
        store.updateData { all -> if (all.any { it.key == entry.key }) all else all + entry }
        return entry
    }

    /** Changes an entry the server does not have. False when it may have it and something changes: it must be sent as it is first. */
    suspend fun edit(key: String, transaction: TransactionInput? = null, transfer: TransferInput? = null): Boolean = sending.withLock {
        var changed = false
        store.updateData { all ->
            all.map {
                if (it.key != key) return@map it
                changed = !it.maybeRecorded || it.transaction == transaction && it.transfer == transfer
                if (it.maybeRecorded) return@map it
                it.copy(transaction = transaction, transfer = transfer, refusal = null)
            }
        }
        changed
    }

    suspend fun delete(key: String) = sending.withLock { remove(key) }

    private suspend fun remove(key: String) {
        store.updateData { all -> all.filterNot { it.key == key } }
    }

    private suspend fun update(key: String, change: (WaitingEntry) -> WaitingEntry) {
        store.updateData { all -> all.map { if (it.key == key) change(it) else it } }
    }

    /**
     * Sends the owner's entries in order, until one gets no answer or the owner is no longer [signedIn]. Calls at the same
     * time wait for each other.
     */
    suspend fun send(owner: String, api: Api, signedIn: () -> Boolean = { true }): Sent = sending.withLock {
        for (entry in entries(owner).first()) {
            if (entry.refusal != null) continue
            if (!signedIn()) return Sent.SIGNED_OUT
            update(entry.key) { it.copy(maybeRecorded = true) }
            try {
                entry.transaction?.let { api.ledger.createTransaction(it, entry.key) }
                entry.transfer?.let { api.ledger.createTransfer(it, entry.key) }
                remove(entry.key)
            } catch (e: ApiException) {
                when {
                    // Recorded, then deleted or moved out of sight: it must not come back.
                    e.code == "already_recorded" -> remove(entry.key)
                    e.isSignedOut -> return notSent(entry, Sent.SIGNED_OUT)
                    e.status == 429 -> return notSent(entry, Sent.LATER)
                    e.status >= 500 -> return Sent.LATER
                    // A refused entry does not use its key: the same one serves after a correction.
                    else -> update(entry.key) { it.copy(maybeRecorded = entry.maybeRecorded && e.code == "key_reused", refusal = e.code) }
                }
            } catch (_: IOException) {
                return Sent.LATER
            } catch (_: SerializationException) {
                // A success this version cannot read: the entry is recorded all the same.
                remove(entry.key)
            }
        }
        Sent.ALL
    }

    /** The server answered without reading the entry: what was known about it before still holds. */
    private suspend fun notSent(entry: WaitingEntry, result: Sent): Sent {
        update(entry.key) { it.copy(maybeRecorded = entry.maybeRecorded) }
        return result
    }

    companion object {
        fun newKey() = UUID.randomUUID().toString()
    }

    private object Entries : Serializer<List<WaitingEntry>> {
        override val defaultValue = emptyList<WaitingEntry>()
        override suspend fun readFrom(input: InputStream): List<WaitingEntry> = try {
            Api.json.decodeFromString(input.readBytes().decodeToString())
        } catch (e: SerializationException) {
            throw CorruptionException("the entries waiting to be sent cannot be read", e)
        }
        override suspend fun writeTo(t: List<WaitingEntry>, output: OutputStream) = output.write(Api.json.encodeToString(t).encodeToByteArray())
    }
}
