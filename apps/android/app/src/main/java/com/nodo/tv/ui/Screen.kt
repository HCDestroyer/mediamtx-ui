package com.nodo.tv.ui

import com.nodo.tv.data.Channel
import com.nodo.tv.data.Statement

sealed interface Screen {
    data object Starting : Screen
    /** The Nodo address; [fresh] when adding another account (starts blank). */
    data class Server(val error: String = "", val fresh: Boolean = false) : Screen
    data object Rejected : Screen
    data class Offline(val retryIn: Int) : Screen
    data class Pending(val code: String, val id: String, val message: String) : Screen
    data object Watch : Screen
    /** The payment screen: cut ([reminder] false) or a reminder before watching. */
    data class Pay(val statement: Statement?, val reminder: Boolean, val cutChannel: Channel?) : Screen
    data class NoAccess(val title: String, val text: String) : Screen
    /** The first time: is this a television or a phone/tablet? */
    data object Mode : Screen
    /** The sign-in of an Xtream account; [server] fills the address (one typed as a Nodo server that was not one). */
    data class Xtream(val error: String = "", val busy: Boolean = false, val server: String = "", val fresh: Boolean = false) : Screen

    /** The accounts saved on this device, to switch between them or add one. */
    data object Accounts : Screen

    /** Nodo Play's Radio: the node's stations while the picture rests (RadioModel). */
    data object Radio : Screen
}
