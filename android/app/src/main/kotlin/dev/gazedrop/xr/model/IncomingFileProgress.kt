package dev.gazedrop.xr.model

data class IncomingFileProgress(
    val transferId: String,
    val sessionId: String,
    val filename: String,
    val mimeType: String,
    val peerName: String,
    val bytesReceived: Long,
    val totalBytes: Long,
)
