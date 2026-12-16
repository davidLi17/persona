package persona.android.ui

import java.lang.reflect.Method
import java.lang.reflect.Modifier
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import persona.core.contracts.HubScope
import persona.core.contracts.api.*
import persona.core.hub.HubError
import persona.core.hub.HubFailure

/** Recording requests retain the route check, including optional repository methods (#32387). */
class MeetingRecordingRouteTest {
    @Test fun onlyWithRouteForwardsMinutesAndRecordingApisAndFailsWithNoNetworkWhenOffline() = runTest {
        val calls = mutableListOf<String>()
        var receivedAudio: ByteArray? = null
        val expectedPut = RecordingPutResponse(
            id = "rec-42",
            revision = 3L,
            status = RecordingPutStatus.Stored,
            name = "Weekly sync",
        )
        val expectedAudio = RecordingAudioPutResponse(gaps = listOf(listOf(4.0, 8.5)))
        val expectedAppend = RecordingSegmentsAppendResponse(
            id = "rec-42",
            revision = 4L,
            next = 2,
            status = RecordingPutStatus.Stored,
        )
        val expectedStates = RecordingSyncStateResponse(
            days = 14,
            audioDays = 7,
            textDays = 30,
            recordings = listOf(RecordingRemoteState(id = "rec-42", revision = 4L, complete = true)),
            deleted = listOf("rec-old"),
        )
        val inner = object : KnowledgeRepository {
            override val scope = HubScope("hub1", "gen1")
            override suspend fun list(kind: KnowledgeKind, tag: String?) = KnowledgeList()
            override suspend fun detail(kind: KnowledgeKind, id: String): KnowledgeDetail = error("unused")
            override suspend fun search(query: String): List<KnowledgeHit> = emptyList()
            override suspend fun makeMinutes(id: String) {
                calls += "makeMinutes:$id"
            }
            override suspend fun addMinutesTodos(id: String, version: Int, actions: List<String>) {
                calls += "addMinutesTodos:$id:$version:${actions.joinToString(",")}"
            }
            override suspend fun putRecording(id: String, upload: RecordingUploadRequest): RecordingPutResponse {
                calls += "putRecording:$id:${upload.revision}:${upload.title}"
                return expectedPut
            }
            override suspend fun putRecordingAudio(id: String, atSeconds: Double, pcm16Bytes: ByteArray): RecordingAudioPutResponse {
                receivedAudio = pcm16Bytes.copyOf()
                calls += "putRecordingAudio:$id:$atSeconds:${pcm16Bytes.size}"
                return expectedAudio
            }
            override suspend fun appendRecordingSegments(
                id: String,
                append: RecordingSegmentsAppendRequest,
            ): RecordingSegmentsAppendResponse {
                calls += "appendRecordingSegments:$id:${append.base}:${append.revision}:${append.from}:${append.segments.size}"
                return expectedAppend
            }
            override suspend fun recordingStates(): RecordingSyncStateResponse {
                calls += "recordingStates"
                return expectedStates
            }
            override suspend fun deleteRecording(id: String): Boolean {
                calls += "deleteRecording:$id"
                return true
            }
        }
        var route = false
        val kept = OnlyWithRoute(inner) { route }
        val upload = RecordingUploadRequest(
            revision = 3L,
            startedAt = "2026-12-15T10:00:00Z",
            duration = 12.5,
            language = "en",
            title = "Weekly sync",
        )
        val audioBytes = byteArrayOf(0x01, 0x02, 0x7F, -0x80)
        val append = RecordingSegmentsAppendRequest(
            base = 3L,
            revision = 4L,
            from = 1,
            segments = listOf(RecordingSegmentWire(start = 1.0, end = 2.5, text = "Hello")),
            duration = 12.5,
            complete = true,
        )

        assertEquals(HubError.NoNetwork, (runCatching { kept.makeMinutes("rec-42") }.exceptionOrNull() as HubFailure).kind)
        assertEquals(
            HubError.NoNetwork,
            (runCatching { kept.addMinutesTodos("rec-42", 2, listOf("a1", "a2")) }.exceptionOrNull() as HubFailure).kind,
        )
        assertEquals(HubError.NoNetwork, (runCatching { kept.putRecording("rec-42", upload) }.exceptionOrNull() as HubFailure).kind)
        assertEquals(
            HubError.NoNetwork,
            (runCatching { kept.putRecordingAudio("rec-42", 1.5, audioBytes) }.exceptionOrNull() as HubFailure).kind,
        )
        assertEquals(
            HubError.NoNetwork,
            (runCatching { kept.appendRecordingSegments("rec-42", append) }.exceptionOrNull() as HubFailure).kind,
        )
        assertEquals(HubError.NoNetwork, (runCatching { kept.recordingStates() }.exceptionOrNull() as HubFailure).kind)
        assertEquals(HubError.NoNetwork, (runCatching { kept.deleteRecording("rec-42") }.exceptionOrNull() as HubFailure).kind)
        assertEquals(emptyList<String>(), calls)
        assertNull(receivedAudio)

        route = true
        kept.makeMinutes("rec-42")
        kept.addMinutesTodos("rec-42", 2, listOf("a1", "a2"))
        assertEquals(expectedPut, kept.putRecording("rec-42", upload))
        assertEquals(expectedAudio, kept.putRecordingAudio("rec-42", 1.5, audioBytes))
        assertArrayEquals(audioBytes, receivedAudio)
        assertEquals(expectedAppend, kept.appendRecordingSegments("rec-42", append))
        assertEquals(expectedStates, kept.recordingStates())
        assertTrue(kept.deleteRecording("rec-42"))
        assertEquals(
            listOf(
                "makeMinutes:rec-42",
                "addMinutesTodos:rec-42:2:a1,a2",
                "putRecording:rec-42:3:Weekly sync",
                "putRecordingAudio:rec-42:1.5:4",
                "appendRecordingSegments:rec-42:3:4:1:1",
                "recordingStates",
                "deleteRecording:rec-42",
            ),
            calls,
        )
    }

    @Test fun onlyWithRouteExplicitlyOverridesEveryKnowledgeRepositoryMethod() {
        val interfaceMethods = KnowledgeRepository::class.java.declaredMethods
            .filter { !it.isSynthetic && !Modifier.isStatic(it.modifiers) && '$' !in it.name }
            .map { it.signature() }
            .toSortedSet()
        val declaredOverrides = OnlyWithRoute::class.java.declaredMethods
            .filter { !it.isSynthetic && !Modifier.isStatic(it.modifiers) && '$' !in it.name }
            .map { it.signature() }
            .toSet()
        val missing = interfaceMethods - declaredOverrides
        assertEquals(
            "OnlyWithRoute must explicitly override every KnowledgeRepository method so defaults never leak in production",
            emptySet<String>(),
            missing,
        )
    }

    private fun Method.signature(): String =
        "$name(${parameterTypes.joinToString(",") { it.name }})"
}
